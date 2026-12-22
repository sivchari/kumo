package eventbridge

import (
	"testing"
	"time"
)

// TestMatchEventPattern_Envelope covers the envelope fields and operators of a
// pattern.
func TestMatchEventPattern_Envelope(t *testing.T) {
	t.Parallel()

	event := PutEventsRequestEntry{
		Source:     testEventSourceMyApp,
		DetailType: testDetailTypeOrder,
		Detail:     `{"tags": ["a", "b"], "items": [{"id": "1", "state": "new"}, {"id": "2", "state": "done"}]}`,
		Time:       &EpochTime{Time: time.Date(2020, time.January, 2, 3, 4, 5, 0, time.UTC)},
		Resources:  []string{"arn:aws:s3:::orders", "arn:aws:s3:::invoices"},
	}
	bare := PutEventsRequestEntry{Source: testEventSourceMyApp}

	tests := []struct {
		name    string
		pattern string
		event   PutEventsRequestEntry
		want    bool
	}{
		{name: "one of the resources", pattern: `{"resources": ["arn:aws:s3:::invoices"]}`, event: event, want: true},
		{name: "none of the resources", pattern: `{"resources": ["arn:aws:s3:::other"]}`, event: event},
		{name: "filter on a resource", pattern: `{"resources": [{"suffix": "orders"}]}`, event: event, want: true},
		{name: "anything-but holds for one element", pattern: `{"resources": [{"anything-but": "arn:aws:s3:::orders"}]}`, event: event, want: true},
		{name: "no resources has no value", pattern: `{"resources": [{"exists": false}]}`, event: bare, want: true},
		{name: "no resources does not exist", pattern: `{"resources": [{"exists": true}]}`, event: bare},
		{name: "time", pattern: `{"time": [{"prefix": "2020-01-02T"}]}`, event: event, want: true},
		{name: "other time", pattern: `{"time": [{"prefix": "2021-"}]}`, event: event},
		{name: "account", pattern: `{"account": ["000000000000"]}`, event: event, want: true},
		{name: "other account", pattern: `{"account": ["111111111111"]}`, event: event},
		{name: "region", pattern: `{"region": ["us-east-1"]}`, event: event, want: true},
		{name: "other region", pattern: `{"region": ["eu-west-1"]}`, event: event},
		{name: "id and version", pattern: `{"id": ["event-id"], "version": ["0"]}`, event: event, want: true},
		{name: "field the envelope lacks", pattern: `{"nope": ["x"]}`, event: event},
		{name: "detail array", pattern: `{"detail": {"tags": ["b"]}}`, event: event, want: true},
		{name: "object in a detail array", pattern: `{"detail": {"items": {"id": ["2"], "state": ["done"]}}}`, event: event, want: true},
		{name: "fields of different array elements", pattern: `{"detail": {"items": {"id": ["1"], "state": ["done"]}}}`, event: event},
		{name: "or", pattern: `{"$or": [{"region": ["eu-west-1"]}, {"source": ["my.app"]}]}`, event: event, want: true},
		{name: "or with no alternative", pattern: `{"$or": [{"region": ["eu-west-1"]}, {"source": ["other"]}]}`, event: event},
		{name: "or beside another field", pattern: `{"source": ["other"], "$or": [{"region": ["us-east-1"]}, {"account": ["x"]}]}`, event: event},
		{name: "nested or", pattern: `{"detail": {"$or": [{"tags": ["z"]}, {"tags": ["a"]}]}}`, event: event, want: true},
		{name: "or of one is a field name", pattern: `{"$or": [{"source": ["my.app"]}]}`, event: event},
		{name: "source without detail", pattern: `{"source": ["my.app"]}`, event: bare, want: true},
		{name: "missing detail", pattern: `{"detail": {"tags": ["a"]}}`, event: bare},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			envelope := NewMemoryStorage().buildEventEnvelope("event-id", defaultEventBusName, &tt.event)

			if got := matchEventPattern(tt.pattern, decodeEnvelope(envelope)); got != tt.want {
				t.Errorf("matchEventPattern(%s) = %v, want %v on %s", tt.pattern, got, tt.want, envelope)
			}
		})
	}
}
