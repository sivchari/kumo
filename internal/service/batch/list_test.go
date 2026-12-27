package batch

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

type describeList struct {
	kind    string
	handler func(*Service) http.HandlerFunc
}

func describeLists() []describeList {
	return []describeList{
		{"computeEnvironments", func(s *Service) http.HandlerFunc { return s.DescribeComputeEnvironments }},
		{"jobQueues", func(s *Service) http.HandlerFunc { return s.DescribeJobQueues }},
	}
}

func newListStorage(names ...string) *MemoryStorage {
	s := NewMemoryStorage()

	for _, name := range names {
		s.ComputeEnvironments[name] = &ComputeEnvironment{ComputeEnvironmentName: name}
		s.JobQueues[name] = &JobQueue{JobQueueName: name}
	}

	return s
}

// describe returns the status, the names in the page and the token of the next one.
func describe(t *testing.T, handler http.HandlerFunc, body string) (int, []string, string) {
	t.Helper()

	w := httptest.NewRecorder()
	handler(w, httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", strings.NewReader(body)))

	var out struct {
		ComputeEnvironments []ComputeEnvironment `json:"computeEnvironments"`
		JobQueues           []JobQueue           `json:"jobQueues"`
		NextToken           string               `json:"nextToken"`
	}

	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}

	names := make([]string, 0, len(out.ComputeEnvironments)+len(out.JobQueues))
	for i := range out.ComputeEnvironments {
		names = append(names, out.ComputeEnvironments[i].ComputeEnvironmentName)
	}

	for i := range out.JobQueues {
		names = append(names, out.JobQueues[i].JobQueueName)
	}

	return w.Code, names, out.NextToken
}

func TestDescribe_Pages(t *testing.T) {
	t.Parallel()

	for _, list := range describeLists() {
		t.Run(list.kind, func(t *testing.T) {
			t.Parallel()

			storage := newListStorage("c", "a", "e", "b", "d")
			handler := list.handler(New(storage))

			_, first, token := describe(t, handler, `{"maxResults":2}`)
			if want := []string{"a", "b"}; !slices.Equal(first, want) || token == "" {
				t.Fatalf("first page = %v, token %q, want %v and a token", first, token, want)
			}

			// The token outlives the resource it names.
			delete(storage.ComputeEnvironments, "c")
			delete(storage.JobQueues, "c")

			_, rest, last := describe(t, handler, `{"maxResults":2,"nextToken":"`+token+`"}`)
			if want := []string{"d", "e"}; !slices.Equal(rest, want) || last != "" {
				t.Fatalf("second page = %v, token %q, want %v and no token", rest, last, want)
			}
		})
	}
}

func TestDescribe_TokenFollowsNameFilter(t *testing.T) {
	t.Parallel()

	for _, list := range describeLists() {
		t.Run(list.kind, func(t *testing.T) {
			t.Parallel()

			handler := list.handler(New(newListStorage("a", "b", "c")))
			filtered := `{"maxResults":1,"` + list.kind + `":["c","a","a"]`

			_, first, token := describe(t, handler, filtered+`}`)

			// The same names in another order, one of them as an ARN, are the same filter.
			_, rest, last := describe(t, handler,
				`{"`+list.kind+`":["arn:aws:batch:us-east-1:000000000000:x/a","c"],"nextToken":"`+token+`"}`)
			if got, want := slices.Concat(first, rest), []string{"a", "c"}; !slices.Equal(got, want) || last != "" {
				t.Fatalf("pages = %v, last token %q, want %v and no token", got, last, want)
			}

			for _, body := range []string{
				`{"nextToken":"` + token + `"}`,
				`{"` + list.kind + `":["a","b"],"nextToken":"` + token + `"}`,
				`{"nextToken":"!"}`,
			} {
				if status, _, _ := describe(t, handler, body); status != http.StatusBadRequest {
					t.Errorf("%s: status = %d, want %d", body, status, http.StatusBadRequest)
				}
			}
		})
	}
}

func TestDescribe_TokenFollowsList(t *testing.T) {
	t.Parallel()

	svc := New(newListStorage("a", "b"))

	_, _, token := describe(t, svc.DescribeComputeEnvironments, `{"maxResults":1}`)

	status, _, _ := describe(t, svc.DescribeJobQueues, `{"nextToken":"`+token+`"}`)
	if status != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d", status, http.StatusBadRequest)
	}
}

func TestDescribe_MaxResultsRange(t *testing.T) {
	t.Parallel()

	tests := []struct {
		body   string
		status int
	}{
		{`{}`, http.StatusOK},
		{`{"maxResults":1}`, http.StatusOK},
		{`{"maxResults":100}`, http.StatusOK},
		{`{"maxResults":0}`, http.StatusBadRequest},
		{`{"maxResults":101}`, http.StatusBadRequest},
		{`{"maxResults":-1}`, http.StatusBadRequest},
	}

	for _, list := range describeLists() {
		handler := list.handler(New(newListStorage("a")))

		for _, tt := range tests {
			if status, _, _ := describe(t, handler, tt.body); status != tt.status {
				t.Errorf("%s %s: status = %d, want %d", list.kind, tt.body, status, tt.status)
			}
		}
	}
}
