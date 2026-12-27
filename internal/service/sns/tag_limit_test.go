package sns

import (
	"errors"
	"fmt"
	"slices"
	"testing"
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
		{name: "50 at once", added: numberedTags(50, "new")},
		{name: "51 at once", added: numberedTags(51, "new"), refused: true},
		{name: "overwrites of 50", before: numberedTags(50, "old"), added: numberedTags(50, "new")},
		{name: "one more than 50", before: numberedTags(50, "old"), added: []Tag{{Key: "extra"}}, refused: true},
		{
			name: "overwrite along with one more", before: numberedTags(50, "old"),
			added: []Tag{{Key: "key-00", Value: "new"}, {Key: "extra"}}, refused: true,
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
