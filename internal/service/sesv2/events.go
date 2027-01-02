package sesv2

import (
	"context"
	"log/slog"
	"slices"
	"strings"

	"github.com/sivchari/kumo/internal/mailparse"
	"github.com/sivchari/kumo/internal/service"
)

// eventRegion is the region of the ARNs that events give.
const eventRegion = "us-east-1"

// eventTimeLayout is how an event record writes a time.
const eventTimeLayout = "2006-01-02T15:04:05.000Z"

// Where the value of a dimension of a CloudWatch destination comes from.
const (
	dimensionFromMessageTag  = "MESSAGE_TAG"
	dimensionFromEmailHeader = "EMAIL_HEADER"
)

// EventPublisher delivers the send event of a message to the service that an
// event destination names.
type EventPublisher interface {
	PublishEvent(ctx context.Context, destination *EventDestination, event *MessageEvent) error
}

// SetEventPublisher sets what delivers events. It must be called before the
// storage is used.
func (s *MemoryStorage) SetEventPublisher(publisher EventPublisher) {
	s.publisher = publisher
}

// DimensionValues returns the dimensions that event has for the destination.
func (d *CloudWatchDestination) DimensionValues(event *MessageEvent) map[string]string {
	values := make(map[string]string, len(d.DimensionConfigurations))

	for _, dimension := range d.DimensionConfigurations {
		value := dimension.DefaultDimensionValue

		switch dimension.DimensionValueSource {
		case dimensionFromMessageTag:
			if tagged := event.Mail.Tags[dimension.DimensionName]; len(tagged) > 0 {
				value = tagged[0]
			}
		case dimensionFromEmailHeader:
			i := slices.IndexFunc(event.Mail.Headers, func(h EventHeader) bool {
				return strings.EqualFold(h.Name, dimension.DimensionName)
			})
			if i >= 0 {
				value = event.Mail.Headers[i].Value
			}
		}

		values[dimension.DimensionName] = value
	}

	return values
}

// publishSendEvents tells the event destinations of the configuration set of
// each message that SES took it. A delivery that fails is logged, as the
// message is sent either way. s.mu must not be held.
func (s *MemoryStorage) publishSendEvents(ctx context.Context, emails ...*SentEmail) {
	// The message is recorded, so a client that goes away changes nothing.
	ctx = context.WithoutCancel(ctx)

	for _, email := range emails {
		event, destinations := s.sendEvent(email)

		for _, destination := range destinations {
			s.publish(ctx, destination, event)
		}
	}
}

func (s *MemoryStorage) publish(ctx context.Context, destination *EventDestination, event *MessageEvent) {
	if s.publisher == nil || destination.PinpointDestination != nil {
		s.undelivered.Do(func() {
			slog.Warn("SES event destination is stored, but kumo delivers nothing to it", "destination", destination.Name)
		})

		return
	}

	if err := s.publisher.PublishEvent(ctx, destination, event); err != nil {
		slog.Warn("SES event was not delivered", "destination", destination.Name, "messageId", event.Mail.MessageID, "error", err)
	}
}

// sendEvent returns the event of email and copies of the destinations that ask
// for it.
func (s *MemoryStorage) sendEvent(email *SentEmail) (*MessageEvent, []*EventDestination) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	set, exists := s.ConfigurationSets[email.ConfigurationSetName]
	if !exists {
		return nil, nil
	}

	var destinations []*EventDestination

	for _, destination := range set.EventDestinations {
		if destination.Enabled && slices.Contains(destination.MatchingEventTypes, eventTypeSend) {
			destinations = append(destinations, destination.clone())
		}
	}

	if len(destinations) == 0 {
		return nil, nil
	}

	identity := mailparse.Address(email.FromEmailAddress)
	if covering := s.senderIdentity(email.FromEmailAddress); covering != nil {
		identity = covering.IdentityName
	}

	return newSendEvent(email, identity), destinations
}

// newSendEvent returns the send event of email, whose sender identity is
// identity.
func newSendEvent(email *SentEmail, identity string) *MessageEvent {
	account := service.AccountID()
	source := mailparse.Address(email.FromEmailAddress)
	_, domain, _ := strings.Cut(source, "@")

	tags := map[string][]string{
		"ses:configuration-set": {email.ConfigurationSetName},
		"ses:from-domain":       {domain},
	}
	for _, tag := range email.EmailTags {
		tags[tag.Name] = append(tags[tag.Name], tag.Value)
	}

	var to, cc, bcc []string
	if d := email.Destination; d != nil {
		to, cc, bcc = d.ToAddresses, d.CcAddresses, d.BccAddresses
	}

	headers := []EventHeader{{Name: "From", Value: email.FromEmailAddress}}
	if len(to) > 0 {
		headers = append(headers, EventHeader{Name: "To", Value: strings.Join(to, ", ")})
	}

	headers = append(headers, EventHeader{Name: "Subject", Value: email.Subject})
	for _, header := range email.Headers {
		headers = append(headers, EventHeader(header))
	}

	return &MessageEvent{
		EventType: "Send",
		Mail: EventMail{
			Timestamp:        email.SentAt.UTC().Format(eventTimeLayout),
			MessageID:        email.MessageID,
			Source:           source,
			SourceArn:        "arn:aws:ses:" + eventRegion + ":" + account + ":identity/" + identity,
			SendingAccountID: account,
			Destination:      slices.Concat(to, cc, bcc),
			Headers:          headers,
			CommonHeaders: EventCommonHeaders{
				From:      []string{email.FromEmailAddress},
				To:        to,
				Cc:        cc,
				Subject:   email.Subject,
				MessageID: email.MessageID,
			},
			Tags: tags,
		},
	}
}
