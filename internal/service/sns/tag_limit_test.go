package sns

import (
	"errors"
	"fmt"
	"slices"
	"testing"
)

const (
	oldValue = "old"
	newValue = "new"
	// firstTagKey is the first key of numberedTags and extraTagKey none of them.
	firstTagKey = "key-00"
	extraTagKey = "extra"
)

// numberedTags returns n tags of distinct keys, each with value.
func numberedTags(n int, value string) []Tag {
	tags := make([]Tag, 0, n)
	for i := range n {
		tags = append(tags, Tag{Key: fmt.Sprintf("key-%02d", i), Value: value})
	}

	return tags
}

func assertTagLimitExceeded(t *testing.T, err error) {
	t.Helper()

	var topicErr *TopicError
	if !errors.As(err, &topicErr) || topicErr.Code != "TagLimitExceeded" {
		t.Errorf("err = %v, want TagLimitExceeded", err)
	}
}

func TestTagResource_Limit(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		before  []Tag
		added   []Tag
		refused bool
	}{
		{name: "50 at once", added: numberedTags(50, newValue)},
		{name: "51 at once", added: numberedTags(51, newValue), refused: true},
		{name: "overwrites of 50", before: numberedTags(50, oldValue), added: numberedTags(50, newValue)},
		{name: "one more than 50", before: numberedTags(50, oldValue), added: []Tag{{Key: extraTagKey}}, refused: true},
		{
			name: "overwrite along with one more", before: numberedTags(50, oldValue),
			added: []Tag{{Key: firstTagKey, Value: newValue}, {Key: extraTagKey}}, refused: true,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			store := NewMemoryStorage("http://localhost:4566")

			topic, err := store.CreateTopic(t.Context(), "limit", nil, slices.Clone(test.before))
			if err != nil {
				t.Fatal(err)
			}

			err = store.TagResource(t.Context(), topic.ARN, test.added)

			want := test.added

			switch {
			case test.refused:
				assertTagLimitExceeded(t, err)

				want = test.before
			case err != nil:
				t.Fatal(err)
			}

			got, err := store.ListTagsForResource(t.Context(), topic.ARN)
			if err != nil {
				t.Fatal(err)
			}

			if !slices.Equal(got, want) {
				t.Errorf("tags = %v, want %v", got, want)
			}
		})
	}
}

// A data directory written before the limit can hold a topic with more tags.
func TestTagResource_AlreadyOverLimit(t *testing.T) {
	t.Parallel()

	store := NewMemoryStorage("http://localhost:4566")

	topic, err := store.CreateTopic(t.Context(), "older", nil, nil)
	if err != nil {
		t.Fatal(err)
	}

	store.Tags[topic.ARN] = numberedTags(51, oldValue)

	if err := store.TagResource(t.Context(), topic.ARN, []Tag{{Key: firstTagKey, Value: newValue}}); err != nil {
		t.Fatalf("overwrite of one of 51 tags: %v", err)
	}

	assertTagLimitExceeded(t, store.TagResource(t.Context(), topic.ARN, []Tag{{Key: extraTagKey}}))

	want := numberedTags(51, oldValue)
	want[0].Value = newValue

	got, err := store.ListTagsForResource(t.Context(), topic.ARN)
	if err != nil {
		t.Fatal(err)
	}

	if !slices.Equal(got, want) {
		t.Errorf("tags = %v, want %v", got, want)
	}
}

func TestCreateTopic_TagLimit(t *testing.T) {
	t.Parallel()

	store := NewMemoryStorage("http://localhost:4566")

	_, err := store.CreateTopic(t.Context(), "over", nil, numberedTags(51, "v"))
	assertTagLimitExceeded(t, err)

	topics, _, err := store.ListTopics(t.Context(), "")
	if err != nil {
		t.Fatal(err)
	}

	if len(topics) != 0 {
		t.Errorf("topics after a refused CreateTopic = %d, want none", len(topics))
	}

	if _, err := store.CreateTopic(t.Context(), "full", nil, numberedTags(50, "v")); err != nil {
		t.Errorf("CreateTopic with 50 tags: %v", err)
	}
}
