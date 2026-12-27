package server

import (
	"maps"
	"net/http"
	"slices"
	"sync"
)

// runningRequests records the requests being served, so that a shutdown can
// tell which it cut off. The zero value is ready to use.
type runningRequests struct {
	mu    sync.Mutex
	kinds map[*http.Request]string
}

// track returns a handler whose requests are recorded while next serves them.
func (rr *runningRequests) track(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Read before next, which may rewrite the request.
		rr.add(r, requestKind(r))
		defer rr.remove(r)

		next.ServeHTTP(w, r)
	})
}

func (rr *runningRequests) add(r *http.Request, kind string) {
	rr.mu.Lock()
	defer rr.mu.Unlock()

	if rr.kinds == nil {
		rr.kinds = make(map[*http.Request]string)
	}

	rr.kinds[r] = kind
}

func (rr *runningRequests) remove(r *http.Request) {
	rr.mu.Lock()
	defer rr.mu.Unlock()

	delete(rr.kinds, r)
}

// list returns the kind of each request being served, sorted.
func (rr *runningRequests) list() []string {
	rr.mu.Lock()
	defer rr.mu.Unlock()

	return slices.Sorted(maps.Values(rr.kinds))
}

// requestKind names what r asks for: its method, and the operation named by the
// AWS JSON protocols or else the path.
func requestKind(r *http.Request) string {
	if target := r.Header.Get("X-Amz-Target"); target != "" {
		return r.Method + " " + target
	}

	return r.Method + " " + r.URL.Path
}
