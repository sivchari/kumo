package eks

import (
	"encoding/base64"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
)

func newListStorage(clusters []string, nodegroups ...string) *MemoryStorage {
	s := NewMemoryStorage()

	for _, name := range clusters {
		s.Clusters[name] = &Cluster{Name: name}
		s.Nodegroups[name] = make(map[string]*Nodegroup)

		for _, nodegroup := range nodegroups {
			s.Nodegroups[name][nodegroup] = &Nodegroup{NodegroupName: nodegroup}
		}
	}

	return s
}

func TestListClusters_Pages(t *testing.T) {
	t.Parallel()

	s := newListStorage([]string{"c", "a", "e", "b", "d"})

	first, token, err := s.ListClusters(t.Context(), 2, "")
	if err != nil {
		t.Fatal(err)
	}

	if want := []string{"a", "b"}; !slices.Equal(first, want) || token == "" {
		t.Fatalf("first page = %v, token %q, want %v and a token", first, token, want)
	}

	// The token outlives the cluster it names.
	delete(s.Clusters, "c")

	rest, token, err := s.ListClusters(t.Context(), 2, token)
	if err != nil {
		t.Fatal(err)
	}

	if want := []string{"d", "e"}; !slices.Equal(rest, want) || token != "" {
		t.Fatalf("second page = %v, token %q, want %v and no token", rest, token, want)
	}
}

func TestListNodegroups_Pages(t *testing.T) {
	t.Parallel()

	s := newListStorage([]string{"pool"}, "c", "a", "b")

	first, token, err := s.ListNodegroups(t.Context(), "pool", 2, "")
	if err != nil {
		t.Fatal(err)
	}

	rest, last, err := s.ListNodegroups(t.Context(), "pool", 2, token)
	if err != nil {
		t.Fatal(err)
	}

	if got, want := slices.Concat(first, rest), []string{"a", "b", "c"}; !slices.Equal(got, want) || last != "" {
		t.Fatalf("pages = %v, last token %q, want %v and no token", got, last, want)
	}
}

func TestList_RefusesForeignTokens(t *testing.T) {
	t.Parallel()

	s := newListStorage([]string{"one", "two"}, "a", "b")

	_, clusters, err := s.ListClusters(t.Context(), 1, "")
	if err != nil {
		t.Fatal(err)
	}

	_, ofOne, err := s.ListNodegroups(t.Context(), "one", 1, "")
	if err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name  string
		list  func(token string) error
		token string
	}{
		{"not base64", func(token string) error {
			_, _, err := s.ListClusters(t.Context(), 1, token)

			return err
		}, "!"},
		{"not a token", func(token string) error {
			_, _, err := s.ListClusters(t.Context(), 1, token)

			return err
		}, base64.URLEncoding.EncodeToString([]byte("two"))},
		{"nodegroup token for clusters", func(token string) error {
			_, _, err := s.ListClusters(t.Context(), 1, token)

			return err
		}, ofOne},
		{"cluster token for nodegroups", func(token string) error {
			_, _, err := s.ListNodegroups(t.Context(), "one", 1, token)

			return err
		}, clusters},
		{"token of another cluster", func(token string) error {
			_, _, err := s.ListNodegroups(t.Context(), "two", 1, token)

			return err
		}, ofOne},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var apiErr *Error
			if err := tt.list(tt.token); !errors.As(err, &apiErr) || apiErr.Code != errInvalidParameter {
				t.Fatalf("error = %v, want %s", err, errInvalidParameter)
			}
		})
	}
}

func TestList_MaxResultsRange(t *testing.T) {
	t.Parallel()

	svc := New(newListStorage([]string{"sole"}, "a"))

	tests := []struct {
		maxResults string
		status     int
	}{
		{"", http.StatusOK},
		{"1", http.StatusOK},
		{"100", http.StatusOK},
		{"0", http.StatusBadRequest},
		{"101", http.StatusBadRequest},
		{"-1", http.StatusBadRequest},
		{"ten", http.StatusBadRequest},
	}

	for _, tt := range tests {
		t.Run(tt.maxResults, func(t *testing.T) {
			t.Parallel()

			target := "/clusters?maxResults=" + tt.maxResults

			clusters := httptest.NewRecorder()
			svc.ListClusters(clusters, httptest.NewRequestWithContext(t.Context(), http.MethodGet, target, http.NoBody))

			req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, target, http.NoBody)
			req.SetPathValue("name", "sole")

			nodegroups := httptest.NewRecorder()
			svc.ListNodegroups(nodegroups, req)

			if clusters.Code != tt.status || nodegroups.Code != tt.status {
				t.Fatalf("status = %d and %d, want %d", clusters.Code, nodegroups.Code, tt.status)
			}
		})
	}
}
