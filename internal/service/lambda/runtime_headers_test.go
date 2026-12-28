package lambda

import (
	"context"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const clientContextHeader = "X-Amz-Client-Context"

// deliverNext sends req to the Invoke handler and answers the invocation that
// reaches the runtime of testFunctionName. It returns the headers of next.
func deliverNext(t *testing.T, svc *Service, req *http.Request) http.Header {
	t.Helper()

	next := pollNext(t, svc, testFunctionName)
	invoked := make(chan struct{})

	go func() {
		defer close(invoked)

		svc.Invoke(httptest.NewRecorder(), req)
	}()

	select {
	case rec := <-next:
		svc.broker.respond(testFunctionName, rec.Header().Get("Lambda-Runtime-Aws-Request-Id"), []byte(`{}`), false)
		<-invoked

		return rec.Header()
	case <-time.After(5 * time.Second):
		t.Fatal("handler never received the invocation")

		return nil
	}
}

func TestRuntimeNext_ClientContext(t *testing.T) {
	t.Parallel()

	const object = `{"custom":{"k":"v"}}`

	spaced := base64.StdEncoding.EncodeToString([]byte("{\n  \"custom\": {\"k\": \"v\"}\n}"))

	for _, tt := range []struct{ name, invocationType, sent, want string }{
		{"synchronous", "", spaced, object},
		{"unpadded", "RequestResponse", strings.TrimRight(spaced, "="), object},
		{"asynchronous", invocationEvent, spaced, ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			req := invokeRequest(t, testFunctionName, tt.invocationType)
			req.Header.Set(clientContextHeader, tt.sent)

			header := deliverNext(t, newRuntimeTestService(t, testFunctionName, 900), req)
			if got := header.Get("Lambda-Runtime-Client-Context"); got != tt.want {
				t.Errorf("Lambda-Runtime-Client-Context = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestInvoke_InvalidClientContext(t *testing.T) {
	t.Parallel()

	encode := func(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }

	for _, tt := range []struct{ name, sent string }{
		{"not base64", "{}"},
		{"not an object", encode("[1]")},
		{"too long", encode(`{"k":"` + strings.Repeat("v", 3000) + `"}`)},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			svc := newRuntimeTestService(t, testFunctionName, 900)
			next := pollNext(t, svc, testFunctionName)

			// Bounds the wait if the invocation is handed over after all.
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()

			req := invokeRequest(t, testFunctionName, "").WithContext(ctx)
			req.Header.Set(clientContextHeader, tt.sent)

			rec := httptest.NewRecorder()
			svc.Invoke(rec, req)
			expect(t, "invoke", rec, http.StatusBadRequest)

			if !strings.Contains(rec.Body.String(), "InvalidRequestContentException") {
				t.Errorf("body = %s, want InvalidRequestContentException", rec.Body)
			}

			select {
			case <-next:
				t.Error("the handler received a refused invocation")
			default:
			}
		})
	}
}
