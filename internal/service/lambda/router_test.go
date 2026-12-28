// This test is outside the package because the server package imports it.
package lambda_test

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/sivchari/kumo/internal/server"
	"github.com/sivchari/kumo/internal/service/lambda"
)

// routedFunction is the function the router tests invoke.
const routedFunction = "fn"

// newRouter returns a router serving a Service with one function.
func newRouter(t *testing.T) *server.Router {
	t.Helper()

	const baseURL = "http://localhost:4566"

	storage := lambda.NewMemoryStorage(baseURL)
	svc := lambda.New(storage, baseURL)

	t.Cleanup(func() {
		if err := svc.Close(); err != nil {
			t.Fatalf("close service: %v", err)
		}
	})

	if _, err := storage.CreateFunction(t.Context(), &lambda.CreateFunctionRequest{
		FunctionName: routedFunction,
		Role:         "arn:aws:iam::000000000000:role/test",
	}); err != nil {
		t.Fatalf("create function: %v", err)
	}

	router := server.NewRouter(slog.New(slog.DiscardHandler))
	svc.RegisterRoutes(router)

	return router
}

// route sends a request through router in the background and returns a channel
// that yields the response.
func route(t *testing.T, router http.Handler, method, path string, header http.Header) <-chan *httptest.ResponseRecorder {
	t.Helper()

	req := httptest.NewRequestWithContext(t.Context(), method, path, strings.NewReader(`{}`))
	for name := range header {
		req.Header.Set(name, header.Get(name))
	}

	done := make(chan *httptest.ResponseRecorder, 1)

	go func() {
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		done <- rec
	}()

	return done
}

// The router names every request before its handler runs, so Invoke has to
// replace both names with the one the function is given.
func TestInvoke_RequestIDThroughRouter(t *testing.T) {
	t.Parallel()

	const runtimePath = "/_runtime/" + routedFunction + "/2018-06-01/runtime/invocation/"

	for _, invocationType := range []string{"RequestResponse", "Event"} {
		t.Run(invocationType, func(t *testing.T) {
			t.Parallel()

			synctest.Test(t, func(t *testing.T) {
				router := newRouter(t)
				next := route(t, router, http.MethodGet, runtimePath+"next", nil)

				// The handler is polling, which makes it the function's runtime.
				synctest.Wait()

				invoked := route(t, router, http.MethodPost, "/2015-03-31/functions/"+routedFunction+"/invocations",
					http.Header{"X-Amz-Invocation-Type": {invocationType}})

				header := (<-next).Header()
				requestID := header.Get("Lambda-Runtime-Aws-Request-Id")
				<-route(t, router, http.MethodPost, runtimePath+requestID+"/response", nil)

				response := <-invoked
				for _, name := range []string{"X-Amzn-Requestid", "X-Amz-Request-Id"} {
					if got := response.Header().Values(name); len(got) != 1 || got[0] != requestID {
						t.Errorf("status %d: %s = %q, want that of the function, %q", response.Code, name, got, requestID)
					}
				}
			})
		})
	}
}
