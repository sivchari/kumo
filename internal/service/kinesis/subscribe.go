package kinesis

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws/protocol/eventstream"
	"github.com/google/uuid"

	"github.com/sivchari/kumo/internal/service"
)

const (
	// subscriptionDuration is how long a subscription lasts.
	subscriptionDuration = 5 * time.Minute
	// subscriptionContention is how long after a subscription another one of
	// the same consumer and shard is refused.
	subscriptionContention = 5 * time.Second
	// subscriptionPoll is how often a subscription looks for new records.
	subscriptionPoll = 200 * time.Millisecond
	// subscriptionHeartbeat is the longest that a subscription stays silent:
	// the AWS SDK for Java gives up on a read after 10 seconds.
	subscriptionHeartbeat = 5 * time.Second

	contentTypeEventStream = "application/vnd.amazon.eventstream"
)

// subscriptionKey is what only one subscription at a time reads.
type subscriptionKey struct {
	consumerARN string
	shardID     string
}

// lease is the hold of one subscription on its key.
type lease struct {
	started time.Time
	// takenOver is closed when a later subscription gets the key.
	takenOver chan struct{}
}

// subscriptions are the leases of the subscriptions being served. They end with
// their connections, so nothing of them is persisted.
type subscriptions struct {
	mu   sync.Mutex
	held map[subscriptionKey]*lease
}

// take gives a new subscription the key, ending the one that held it unless
// that one is too young to be replaced.
func (s *subscriptions) take(key subscriptionKey) (*lease, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := time.Now()

	if old, ok := s.held[key]; ok {
		if now.Sub(old.started) < subscriptionContention {
			return nil, &ServiceError{Code: errResourceInUse, Message: "The consumer is already subscribed to shard " + key.shardID}
		}

		close(old.takenOver)
	}

	if s.held == nil {
		s.held = map[subscriptionKey]*lease{}
	}

	taken := &lease{started: now, takenOver: make(chan struct{})}
	s.held[key] = taken

	return taken, nil
}

// release gives up the key unless another subscription has it by now.
func (s *subscriptions) release(key subscriptionKey, taken *lease) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.held[key] == taken {
		delete(s.held, key)
	}
}

// subscription is the reading of a shard for one SubscribeToShard call.
type subscription struct {
	consumer resourceRef
	key      subscriptionKey
	lease    *lease
	// iterator is where the next event reads from.
	iterator string
}

// SubscribeToShard handles the SubscribeToShard API, whose response is a stream
// of events.
func (s *Service) SubscribeToShard(w http.ResponseWriter, r *http.Request) {
	var req SubscribeToShardRequest
	if err := decodeRequest(r, &req); err != nil {
		writeError(w, r, errValidation, "Invalid request body", http.StatusBadRequest)

		return
	}

	sub, err := s.subscribe(r.Context(), &req)
	if err != nil {
		handleError(w, r, err)

		return
	}

	defer s.subscriptions.release(sub.key, sub.lease)

	ctx, cancel := service.WaitingContext(r.Context())
	defer cancel()

	s.push(ctx, newEventWriter(w, r), sub)
}

// subscribe checks a request and takes the shard for it.
func (s *Service) subscribe(ctx context.Context, req *SubscribeToShardRequest) (*subscription, error) {
	ref, err := resolveConsumer("", "", req.ConsumerARN)
	if err != nil {
		return nil, err
	}

	if _, _, err := s.storage.StreamConsumer(ctx, ref); err != nil {
		return nil, fmt.Errorf("failed to get consumer: %w", err)
	}

	from := req.StartingPosition
	if from == nil {
		return nil, &ServiceError{Code: errValidation, Message: "StartingPosition is required"}
	}

	seconds, err := startingSeconds(from.Type, from.Timestamp)
	if err != nil {
		return nil, err
	}

	iterator, err := s.storage.GetShardIterator(ctx, ref.stream, req.ShardID, from.Type, from.SequenceNumber, seconds)
	if err != nil {
		return nil, fmt.Errorf("failed to get shard iterator: %w", err)
	}

	key := subscriptionKey{consumerARN: req.ConsumerARN, shardID: req.ShardID}

	taken, err := s.subscriptions.take(key)
	if err != nil {
		return nil, err
	}

	return &subscription{consumer: ref, key: key, lease: taken, iterator: iterator}, nil
}

// push sends the records of the shard as they arrive, until the shard ends, the
// subscription runs out or is taken over, or ctx ends.
func (s *Service) push(ctx context.Context, events *eventWriter, sub *subscription) {
	// The SDKs do not return from the call before this event.
	if events.event("initial-response", struct{}{}) != nil {
		return
	}

	expired := time.NewTimer(subscriptionDuration)
	defer expired.Stop()

	poll := time.NewTicker(subscriptionPoll)
	defer poll.Stop()

	var sent time.Time

	for {
		event, err := s.nextEvent(ctx, sub)
		if err != nil {
			events.fail(err)

			return
		}

		ended := event.ContinuationSequenceNumber == ""

		if ended || len(event.Records) > 0 || time.Since(sent) >= subscriptionHeartbeat {
			if events.event("SubscribeToShardEvent", event) != nil {
				return
			}

			sent = time.Now()
		}

		if ended {
			return
		}

		select {
		case <-ctx.Done():
			return
		case <-expired.C:
			return
		case <-sub.lease.takenOver:
			events.fail(&ServiceError{Code: errResourceInUse, Message: "Another subscription took over the shard"})

			return
		case <-poll.C:
		}
	}
}

// nextEvent reads what follows in the shard. At the end of a closed shard the
// event names the child shards and has no continuation sequence number, which
// is how consumers tell that the shard has ended.
func (s *Service) nextEvent(ctx context.Context, sub *subscription) (*SubscribeToShardEvent, error) {
	if _, _, err := s.storage.StreamConsumer(ctx, sub.consumer); err != nil {
		return nil, fmt.Errorf("failed to get consumer: %w", err)
	}

	records, next, millisBehind, err := s.storage.GetRecords(ctx, sub.iterator, 0)
	if err != nil {
		return nil, fmt.Errorf("failed to get records: %w", err)
	}

	event := &SubscribeToShardEvent{Records: recordOutputs(records), MillisBehindLatest: millisBehind}

	if next == "" {
		event.ChildShards, err = s.storage.ChildShards(ctx, sub.consumer.stream, sub.key.shardID)
		if err != nil {
			return nil, fmt.Errorf("failed to get child shards: %w", err)
		}

		return event, nil
	}

	position, err := decodeShardIterator(next, time.Now())
	if err != nil {
		return nil, err
	}

	// The last sequence number that was read, so that AFTER_SEQUENCE_NUMBER
	// goes on from here. A position that has read nothing of the shard is its
	// starting sequence number.
	last := position.Key
	if position.Position > position.Key {
		last = position.Position - 1
	}

	event.ContinuationSequenceNumber = formatSequenceNumber(last, position.Key)
	sub.iterator = next

	return event, nil
}

// eventWriter writes the messages of an event stream, in the format of the
// request.
type eventWriter struct {
	w           http.ResponseWriter
	encoder     *eventstream.Encoder
	contentType string
	marshal     func(any) ([]byte, error)
}

func newEventWriter(w http.ResponseWriter, r *http.Request) *eventWriter {
	events := &eventWriter{w: w, encoder: eventstream.NewEncoder(), contentType: contentTypeJSON, marshal: json.Marshal}
	if isCBOR(r) {
		events.contentType, events.marshal = contentTypeCBOR, cborEncoding.Marshal
	}

	w.Header().Set("Content-Type", contentTypeEventStream)
	w.Header().Set("X-Amzn-Requestid", uuid.New().String())

	return events
}

// event sends an event.
func (e *eventWriter) event(eventType string, payload any) error {
	return e.send("event", ":event-type", eventType, payload)
}

// fail sends the exception that ends the stream. A client that has gone away
// cannot be told, so a failure to send it is ignored.
func (e *eventWriter) fail(err error) {
	var svcErr *ServiceError
	if !errors.As(err, &svcErr) {
		svcErr = &ServiceError{Code: "InternalFailureException", Message: err.Error()}
	}

	_ = e.send("exception", ":exception-type", svcErr.Code, ErrorResponse{Type: svcErr.Code, Message: svcErr.Message})
}

// send writes one message and flushes it to the client.
func (e *eventWriter) send(messageType, nameHeader, name string, payload any) error {
	data, err := e.marshal(payload)
	if err != nil {
		return fmt.Errorf("failed to encode %s: %w", name, err)
	}

	message := eventstream.Message{Payload: data}
	message.Headers.Set(":message-type", eventstream.StringValue(messageType))
	message.Headers.Set(nameHeader, eventstream.StringValue(name))
	message.Headers.Set(":content-type", eventstream.StringValue(e.contentType))

	if err := e.encoder.Encode(e.w, message); err != nil {
		return fmt.Errorf("failed to write %s: %w", name, err)
	}

	if err := http.NewResponseController(e.w).Flush(); err != nil {
		return fmt.Errorf("failed to flush %s: %w", name, err)
	}

	return nil
}
