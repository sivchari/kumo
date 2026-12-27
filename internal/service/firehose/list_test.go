package firehose

import (
	"net/http"
	"slices"
	"testing"
)

func TestListDeliveryStreams_AfterMissingName(t *testing.T) {
	t.Parallel()

	s := NewMemoryStorage()
	for _, name := range []string{"e", "a", "c"} {
		s.Streams[name] = &StreamData{Stream: &DeliveryStream{DeliveryStreamName: name}}
	}

	tests := []struct {
		start string
		want  []string
	}{
		{"", []string{"a", "c", "e"}},
		{"a", []string{"c", "e"}},
		{"b", []string{"c", "e"}},
		{"e", []string{}},
		{"f", []string{}},
	}

	for _, tt := range tests {
		t.Run(tt.start, func(t *testing.T) {
			t.Parallel()

			got, _, err := s.ListDeliveryStreams(t.Context(), "", tt.start, 0)
			if err != nil {
				t.Fatal(err)
			}

			if !slices.Equal(got, tt.want) {
				t.Fatalf("names after %q = %v, want %v", tt.start, got, tt.want)
			}
		})
	}
}

func TestListTagsForDeliveryStream_AfterMissingKey(t *testing.T) {
	t.Parallel()

	s := NewMemoryStorage()
	s.Streams["stream"] = &StreamData{
		Stream: &DeliveryStream{DeliveryStreamName: "stream"},
		Tags:   map[string]string{tagKeyApp: "1", tagKeyTeam: "2"},
	}

	got, _, err := s.ListTagsForDeliveryStream(t.Context(), "stream", tagKeyEnv, 0)
	if err != nil {
		t.Fatal(err)
	}

	if want := []Tag{{Key: tagKeyTeam, Value: "2"}}; !slices.Equal(got, want) {
		t.Fatalf("tags after a removed key = %v, want %v", got, want)
	}
}

func TestListDeliveryStreams_LimitRange(t *testing.T) {
	t.Parallel()

	svc := newTagTestService(t)

	tests := []struct {
		body   string
		status int
	}{
		{`{"Limit":10000}`, http.StatusOK},
		{`{"Limit":10001}`, http.StatusBadRequest},
		{`{"Limit":-1}`, http.StatusBadRequest},
	}

	for _, tt := range tests {
		t.Run(tt.body, func(t *testing.T) {
			t.Parallel()

			if w := dispatchTag(t, svc, "ListDeliveryStreams", tt.body); w.Code != tt.status {
				t.Fatalf("got %d, want %d (body=%s)", w.Code, tt.status, w.Body.String())
			}
		})
	}
}
