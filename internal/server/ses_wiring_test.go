package server

import (
	"encoding/json"
	"testing"

	"github.com/sivchari/kumo/internal/service"
	"github.com/sivchari/kumo/internal/service/firehose"
	"github.com/sivchari/kumo/internal/service/sesv2"
)

// No API reads the records of a delivery stream back, so the delivery to
// Firehose is checked in its storage.
func TestWireSESEvents_Firehose(t *testing.T) {
	t.Parallel()

	const (
		set    = "events"
		stream = "ses-events"
	)

	mail := sesv2.NewMemoryStorage()
	streams := firehose.NewMemoryStorage()
	registry := service.NewRegistry()
	registry.Register(sesv2.New(mail))
	registry.Register(firehose.New(streams))
	wireSESEvents(registry)

	ctx := t.Context()
	if _, err := streams.CreateDeliveryStream(ctx, &firehose.CreateDeliveryStreamInput{DeliveryStreamName: stream}); err != nil {
		t.Fatal(err)
	}

	if _, err := mail.CreateConfigurationSet(ctx, &sesv2.CreateConfigurationSetRequest{ConfigurationSetName: set}); err != nil {
		t.Fatal(err)
	}

	err := mail.UpdateConfigurationSet(ctx, set, func(s *sesv2.ConfigurationSet) error {
		return s.AddEventDestination(&sesv2.EventDestination{
			Name:               "stream",
			Enabled:            true,
			MatchingEventTypes: []string{"SEND"},
			KinesisFirehoseDestination: &sesv2.KinesisFirehoseDestination{
				DeliveryStreamArn: "arn:aws:firehose:us-east-1:000000000000:deliverystream/" + stream,
			},
		})
	})
	if err != nil {
		t.Fatal(err)
	}

	id, err := mail.RecordEmail(ctx, &sesv2.SentEmail{FromEmailAddress: "from@example.com", ConfigurationSetName: set})
	if err != nil {
		t.Fatal(err)
	}

	records := streams.Streams[stream].Records
	if len(records) != 1 {
		t.Fatalf("the stream has %d records, want 1", len(records))
	}

	var event sesv2.MessageEvent
	if err := json.Unmarshal(records[0].Data, &event); err != nil {
		t.Fatal(err)
	}

	if event.EventType != "Send" || event.Mail.MessageID != id {
		t.Errorf("record = %s, want the Send event of %s", records[0].Data, id)
	}
}
