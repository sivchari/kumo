package eventbridge

import (
	"context"
	"encoding/json"
	"slices"
	"testing"
)

func TestUnmarshalJSON_MigratesDefaultBusRuleARNs(t *testing.T) {
	t.Parallel()

	const (
		oldARN    = "arn:aws:events:eu-west-1:111122223333:rule/default/nightly"
		newARN    = "arn:aws:events:eu-west-1:111122223333:rule/nightly"
		customARN = "arn:aws:events:eu-west-1:111122223333:rule/orders/nightly"
	)

	snapshot := `{
		"eventBuses": {"default": {"name": "default"}, "orders": {"name": "orders"}},
		"rules": {
			"default": {"nightly": {"name": "nightly", "arn": "` + oldARN + `", "eventBusName": "default"}},
			"orders": {"nightly": {"name": "nightly", "arn": "` + customARN + `", "eventBusName": "orders"}}
		},
		"tags": {
			"` + oldARN + `": [{"Key": "team", "Value": "a"}],
			"` + customARN + `": [{"Key": "team", "Value": "b"}]
		}
	}`

	s := NewMemoryStorage()
	if err := json.Unmarshal([]byte(snapshot), s); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}

	tests := []struct {
		bus  string
		arn  string
		tags []Tag
	}{
		{bus: defaultEventBusName, arn: newARN, tags: []Tag{{Key: "team", Value: "a"}}},
		{bus: "orders", arn: customARN, tags: []Tag{{Key: "team", Value: "b"}}},
	}

	for _, tt := range tests {
		rule, err := s.DescribeRule(context.Background(), tt.bus, "nightly")
		if err != nil {
			t.Fatalf("DescribeRule(%s): %v", tt.bus, err)
		}

		if rule.Arn != tt.arn {
			t.Errorf("Arn of the %s rule = %s, want %s", tt.bus, rule.Arn, tt.arn)
		}

		tags, err := s.ListTagsForResource(context.Background(), tt.arn)
		if err != nil {
			t.Fatalf("ListTagsForResource(%s): %v", tt.arn, err)
		}

		if !slices.Equal(tags, tt.tags) {
			t.Errorf("tags of %s = %v, want %v", tt.arn, tags, tt.tags)
		}
	}

	if _, ok := s.Tags[oldARN]; ok {
		t.Errorf("tags are still stored under %s", oldARN)
	}
}
