package sns

import (
	"errors"
	"strings"
	"testing"
)

func TestCreateTopic_ExistingTopic(t *testing.T) {
	t.Parallel()

	const (
		policy          = `{"Version":"2012-10-17","Statement":[]}`
		otherAttributes = "different attributes"
		otherTags       = "different tags"
	)

	team := Tag{Key: "team", Value: "payments"}
	stage := Tag{Key: "stage", Value: "test"}
	created := map[string]string{attrDisplayName: "Orders", attrPolicy: policy}

	tests := []struct {
		name       string
		attributes map[string]string
		tags       []Tag
		want       string
	}{
		{name: "nothing named"},
		{name: "the same", attributes: created, tags: []Tag{stage, team}},
		{name: "some of the tags", tags: []Tag{team}},
		{name: "policy laid out differently", attributes: map[string]string{attrPolicy: `{ "Statement": [], "Version": "2012-10-17" }`}},
		{name: "defaults spelled out", attributes: map[string]string{attrFifoTopic: attrValueFalse, attrTracingConfig: tracingPassThrough, "KmsMasterKeyId": ""}},
		{name: "another display name", attributes: map[string]string{attrDisplayName: "Invoices"}, want: otherAttributes},
		{name: "another policy", attributes: map[string]string{attrPolicy: `{"Version":"2008-10-17","Statement":[]}`}, want: otherAttributes},
		{name: "an attribute the topic was not given", attributes: map[string]string{"KmsMasterKeyId": "alias/aws/sns"}, want: otherAttributes},
		{name: "another tag value", tags: []Tag{{Key: team.Key, Value: "search"}}, want: otherTags},
		{name: "another tag", tags: []Tag{team, {Key: "owner", Value: "me"}}, want: otherTags},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			store := NewMemoryStorage("")

			first, err := store.CreateTopic(t.Context(), "existing", created, []Tag{team, stage})
			if err != nil {
				t.Fatalf("CreateTopic: %v", err)
			}

			again, err := store.CreateTopic(t.Context(), "existing", tt.attributes, tt.tags)

			var topicErr *TopicError

			switch {
			case tt.want == "":
				if err != nil || again.ARN != first.ARN {
					t.Errorf("CreateTopic = %v, %v, want the existing topic", again, err)
				}
			case !errors.As(err, &topicErr) || topicErr.Code != errInvalidParameter || !strings.HasSuffix(topicErr.Message, tt.want):
				t.Errorf("CreateTopic error = %v, want InvalidParameter ending in %q", err, tt.want)
			}
		})
	}
}
