package firehose

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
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

func TestList_LimitRange(t *testing.T) {
	t.Parallel()

	svc := newTagTestService(t)
	createStreamWithTags(t, svc, "limited", "")

	lists := []struct {
		handler http.HandlerFunc
		fields  string
		max     int
	}{
		{svc.ListDeliveryStreams, ``, 10000},
		{svc.ListTagsForDeliveryStream, `"DeliveryStreamName":"limited",`, 50},
	}

	for _, list := range lists {
		for limit, status := range map[int]int{
			-1:           http.StatusBadRequest,
			0:            http.StatusBadRequest,
			1:            http.StatusOK,
			list.max:     http.StatusOK,
			list.max + 1: http.StatusBadRequest,
		} {
			body := fmt.Sprintf(`{%s"Limit":%d}`, list.fields, limit)
			w := httptest.NewRecorder()
			list.handler(w, httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", strings.NewReader(body)))

			if w.Code != status {
				t.Errorf("%s: got %d, want %d (body=%s)", body, w.Code, status, w.Body.String())
			}
		}
	}
}
