package sns

import (
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
)

const httpTestTimeout = 5 * time.Second

// newRecordingEndpoint starts an endpoint that records the bodies posted to it
// and answers each request with status(n), n counting requests from 1. A
// status of 0 drops the connection without an answer.
//
// The URL has a path of its own: a test can end with deliveries still pending,
// and a later server may get its port. Those requests are not recorded.
func newRecordingEndpoint(t *testing.T, status func(n int) int) (string, <-chan string) {
	t.Helper()

	posts := make(chan string, 64)
	path := "/" + uuid.NewString()

	var count atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != path {
			w.WriteHeader(http.StatusNotFound)

			return
		}

		body, _ := io.ReadAll(r.Body)
		posts <- string(body)

		code := status(int(count.Add(1)))
		if code == 0 {
			panic(http.ErrAbortHandler)
		}

		w.WriteHeader(code)
	}))
	t.Cleanup(srv.Close)

	return srv.URL + path, posts
}

func nextPost(t *testing.T, posts <-chan string) string {
	t.Helper()

	select {
	case body := <-posts:
		return body
	case <-time.After(httpTestTimeout):
		t.Fatal("timed out waiting for a request to the endpoint")

		return ""
	}
}

// newConfirmedHTTPTopic returns storage with a topic and a confirmed http
// subscription of raw deliveries, having consumed the confirmation request.
func newConfirmedHTTPTopic(t *testing.T, status func(n int) int) (*MemoryStorage, string, <-chan string) {
	t.Helper()

	endpoint, posts := newRecordingEndpoint(t, status)

	store := NewMemoryStorage("")
	store.http.retryDelay = time.Millisecond

	topic, err := store.CreateTopic(t.Context(), "http-topic", nil, nil)
	if err != nil {
		t.Fatal(err)
	}

	sub, err := store.Subscribe(t.Context(), topic.ARN, protocolHTTP, endpoint, map[string]string{subscriptionAttrRawMessageDelivery: attrValueTrue})
	if err != nil {
		t.Fatal(err)
	}

	nextPost(t, posts)

	if _, err := store.ConfirmSubscription(t.Context(), topic.ARN, confirmationToken(sub.ARN), false); err != nil {
		t.Fatal(err)
	}

	return store, topic.ARN, posts
}

func publishHTTP(t *testing.T, store *MemoryStorage, topicARN, message string) {
	t.Helper()

	if _, err := store.Publish(t.Context(), topicARN, message, "", "", "", "", nil); err != nil {
		t.Fatal(err)
	}
}

func TestPublish_HTTPRetries(t *testing.T) {
	t.Parallel()

	// firstAnswers answers the first n attempts with code and the rest with 200.
	firstAnswers := func(n, code int) func(int) int {
		return func(attempt int) int {
			if attempt <= n {
				return code
			}

			return http.StatusOK
		}
	}

	tests := []struct {
		name   string
		status func(attempt int) int
		want   int
	}{
		{"503 then success", firstAnswers(2, http.StatusServiceUnavailable), 3},
		{"429 then success", firstAnswers(1, http.StatusTooManyRequests), 2},
		{"dropped connection then success", firstAnswers(1, 0), 2},
		{"gives up after the retries", func(int) int { return http.StatusInternalServerError }, httpDeliveryRetries + 1},
		{"400 is permanent", func(int) int { return http.StatusBadRequest }, 1},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			// The first request is the confirmation and must succeed.
			store, topicARN, posts := newConfirmedHTTPTopic(t, func(n int) int {
				if n == 1 {
					return http.StatusOK
				}

				return tt.status(n - 1)
			})

			publishHTTP(t, store, topicARN, "first")
			publishHTTP(t, store, topicARN, "follow-up")

			// The follow-up is posted after the last attempt of the first message.
			attempts := 0
			for nextPost(t, posts) != "follow-up" {
				attempts++
			}

			if attempts != tt.want {
				t.Errorf("attempts for the first message = %d, want %d", attempts, tt.want)
			}
		})
	}
}

// An endpoint that answers any 2xx has the message, which therefore does not
// move to a dead-letter queue.
func TestHTTPDeliverer_NoContentIsDelivered(t *testing.T) {
	t.Parallel()

	endpoint, posts := newRecordingEndpoint(t, func(int) int { return http.StatusNoContent })

	newHTTPDeliverer().send(httpRequest{
		url:        endpoint,
		header:     http.Header{},
		deadLetter: func() { t.Error("the message was moved to the dead-letter queue") },
	})

	nextPost(t, posts)
}
