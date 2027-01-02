package kinesis

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws/protocol/eventstream"
	"github.com/fxamacker/cbor/v2"
)

// streamRecorder is a response recorder that can be read while the handler
// writes to it.
type streamRecorder struct {
	mu  sync.Mutex
	rec *httptest.ResponseRecorder
}

func (r *streamRecorder) Header() http.Header { return r.rec.Header() }

func (r *streamRecorder) WriteHeader(status int) {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.rec.WriteHeader(status)
}

func (r *streamRecorder) Write(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	n, err := r.rec.Write(p)
	if err != nil {
		return n, fmt.Errorf("record: %w", err)
	}

	return n, nil
}

// Flush lets the handler flush, which a recorder has nothing to do for.
func (r *streamRecorder) Flush() {}

// body returns what was written so far.
func (r *streamRecorder) body() []byte {
	r.mu.Lock()
	defer r.mu.Unlock()

	return bytes.Clone(r.rec.Body.Bytes())
}

// subscriber is a SubscribeToShard call being served in a synctest bubble.
type subscriber struct {
	rec    *streamRecorder
	cancel context.CancelFunc
	done   chan struct{}
}

// status is the status of the response, for a call that has returned or
// written.
func (s *subscriber) status() int {
	s.rec.mu.Lock()
	defer s.rec.mu.Unlock()

	return s.rec.rec.Code
}

// subscribeShard calls SubscribeToShard of the first shard of the test stream.
func subscribeShard(t *testing.T, svc *Service, consumerARN string) *subscriber {
	t.Helper()

	body := fmt.Sprintf(`{"ConsumerARN":%q,"ShardId":%q,"StartingPosition":{"Type":"TRIM_HORIZON"}}`, consumerARN, testShardID)

	return startSubscription(t, svc, contentTypeJSON, []byte(body))
}

// startSubscription calls SubscribeToShard and waits until it is served or
// answered.
func startSubscription(t *testing.T, svc *Service, contentType string, body []byte) *subscriber {
	t.Helper()

	ctx, cancel := context.WithCancel(t.Context())
	req := httptest.NewRequestWithContext(ctx, http.MethodPost, "/", bytes.NewReader(body))
	req.Header.Set("Content-Type", contentType)

	call := &subscriber{rec: &streamRecorder{rec: httptest.NewRecorder()}, cancel: cancel, done: make(chan struct{})}

	go func() {
		defer close(call.done)

		svc.SubscribeToShard(call.rec, req)
	}()

	synctest.Wait()

	return call
}

// ended reports whether the call has returned.
func (s *subscriber) ended() bool {
	select {
	case <-s.done:
		return true
	default:
		return false
	}
}

// messages returns the names of the events and exceptions received so far,
// after the initial response.
func (s *subscriber) messages(t *testing.T) []string {
	t.Helper()

	var names []string

	decoder := eventstream.NewDecoder()
	body := bytes.NewReader(s.rec.body())

	for {
		message, err := decoder.Decode(body, nil)
		if errors.Is(err, io.EOF) {
			return names
		}

		if err != nil {
			t.Fatalf("decode: %v", err)
		}

		name := message.Headers.Get(":event-type")
		if name == nil {
			name = message.Headers.Get(":exception-type")
		}

		if name.String() != "initial-response" {
			names = append(names, name.String())
		}
	}
}

// newSubscribedService returns a service whose test stream has a consumer.
func newSubscribedService(t *testing.T) (*Service, string) {
	t.Helper()

	store := NewMemoryStorage()
	createKinesisTestStream(t, store)

	consumer, err := store.RegisterStreamConsumer(t.Context(), testStreamName, "reader", nil)
	if err != nil {
		t.Fatalf("RegisterStreamConsumer: %v", err)
	}

	return New(store), consumer.ARN
}

// An idle subscription says that it is alive often enough for the Java SDK,
// delivers what arrives, and ends after five minutes.
func TestSubscribeToShard_Lifetime(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		svc, consumerARN := newSubscribedService(t)
		call := subscribeShard(t, svc, consumerARN)

		if got := len(call.messages(t)); got != 1 {
			t.Errorf("at the start: %d events, want 1", got)
		}

		time.Sleep(subscriptionHeartbeat)
		synctest.Wait()

		if got := len(call.messages(t)); got != 2 {
			t.Errorf("after a silent %s: %d events, want 2", subscriptionHeartbeat, got)
		}

		putString(t, svc, youngRecord)
		time.Sleep(subscriptionPoll)
		synctest.Wait()

		if got := len(call.messages(t)); got != 3 {
			t.Errorf("after a record: %d events, want 3", got)
		}

		time.Sleep(subscriptionDuration - subscriptionHeartbeat - 2*subscriptionPoll)
		synctest.Wait()

		if call.ended() {
			t.Fatal("ended before five minutes")
		}

		time.Sleep(2 * subscriptionPoll)
		synctest.Wait()

		if !call.ended() {
			t.Fatal("still subscribed after five minutes")
		}
	})
}

// A second subscription of a consumer to a shard is refused for five seconds,
// and takes over afterwards.
func TestSubscribeToShard_Contention(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		svc, consumerARN := newSubscribedService(t)
		first := subscribeShard(t, svc, consumerARN)

		time.Sleep(subscriptionContention - time.Millisecond)

		refused := subscribeShard(t, svc, consumerARN)

		var body ErrorResponse
		if err := json.Unmarshal(refused.rec.body(), &body); err != nil || body.Type != errResourceInUse {
			t.Errorf("within %s: status %d, body %s", subscriptionContention, refused.status(), refused.rec.body())
		}

		time.Sleep(time.Millisecond)

		second := subscribeShard(t, svc, consumerARN)

		if !first.ended() || !slices.Contains(first.messages(t), errResourceInUse) {
			t.Errorf("the first subscription: ended %t, messages %v", first.ended(), first.messages(t))
		}

		// The one that took over holds the shard although the first has
		// released it.
		again := subscribeShard(t, svc, consumerARN)
		if again.status() != http.StatusBadRequest {
			t.Errorf("right after a takeover: status %d", again.status())
		}

		second.cancel()
		synctest.Wait()

		// A client that hangs up frees the shard at once.
		third := subscribeShard(t, svc, consumerARN)
		if third.status() != http.StatusOK {
			t.Errorf("after the client hung up: status %d", third.status())
		}

		third.cancel()
		synctest.Wait()
	})
}

// A subscriber that speaks CBOR, as the Java SDK does, gets CBOR events.
func TestSubscribeToShard_CBOR(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		svc, consumerARN := newSubscribedService(t)
		putString(t, svc, youngRecord)

		body, err := cbor.Marshal(map[string]any{
			"ConsumerARN":      consumerARN,
			"ShardId":          testShardID,
			"StartingPosition": map[string]any{"Type": "AT_TIMESTAMP", "Timestamp": cbor.Tag{Number: 1, Content: 0}},
		})
		if err != nil {
			t.Fatalf("Marshal: %v", err)
		}

		call := startSubscription(t, svc, contentTypeCBOR, body)
		call.cancel()
		synctest.Wait()

		decoder := eventstream.NewDecoder()
		stream := bytes.NewReader(call.rec.body())

		// The initial response, then the event with the record.
		var message eventstream.Message

		for range 2 {
			if message, err = decoder.Decode(stream, nil); err != nil {
				t.Fatalf("Decode: %v", err)
			}
		}

		if got := message.Headers.Get(":content-type"); got == nil || got.String() != contentTypeCBOR {
			t.Errorf(":content-type = %v", got)
		}

		var event struct{ Records []struct{ Data []byte } }
		if err := cbor.Unmarshal(message.Payload, &event); err != nil {
			t.Fatalf("Unmarshal %x: %v", message.Payload, err)
		}

		if len(event.Records) != 1 || string(event.Records[0].Data) != youngRecord {
			t.Errorf("records = %v", event.Records)
		}
	})
}

// A subscription ends with an exception when its consumer is deregistered.
func TestSubscribeToShard_Deregistered(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		svc, consumerARN := newSubscribedService(t)
		call := subscribeShard(t, svc, consumerARN)

		request := fmt.Sprintf(`{"ConsumerARN":%q}`, consumerARN)
		if status := jsonCall(t, svc, "DeregisterStreamConsumer", request, nil); status != http.StatusOK {
			t.Fatalf("DeregisterStreamConsumer: status %d", status)
		}

		time.Sleep(subscriptionPoll)
		synctest.Wait()

		if !call.ended() || !slices.Contains(call.messages(t), errResourceNotFound) {
			t.Errorf("ended %t, messages %v", call.ended(), call.messages(t))
		}
	})
}
