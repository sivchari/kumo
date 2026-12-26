package lambda

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// delivererFunc adapts a function to asyncDeliverer.
type delivererFunc func(payload []byte) deliveryResult

func (f delivererFunc) deliver(_ context.Context, _ string, payload []byte) deliveryResult {
	return f(payload)
}

// panickingTransport panics on every request.
type panickingTransport struct{}

func (panickingTransport) RoundTrip(*http.Request) (*http.Response, error) { panic("transport bug") }

func TestAsyncDispatcher_PanicDropsOnlyItsEvent(t *testing.T) {
	t.Parallel()

	d := newAsyncDispatcher()
	delivered := make(chan string, 1)

	d.enqueue("fn", delivererFunc(func([]byte) deliveryResult { panic("deliverer bug") }), []byte("first"))
	d.enqueue("fn", delivererFunc(func(payload []byte) deliveryResult {
		delivered <- string(payload)

		return asyncDelivered
	}), []byte("second"))

	select {
	case got := <-delivered:
		if got != "second" {
			t.Errorf("delivered %q, want second", got)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the event queued behind the panicking one was never delivered")
	}

	d.close()
}

// net/http recovers a panicking handler and keeps serving, so a gate held
// across the panic would block every later invocation of the function.
func TestInvoke_PanicReleasesTheGate(t *testing.T) {
	t.Parallel()

	svc := newInvokeTestService(t, "panicking", "http://127.0.0.1:0/invoke")
	svc.async.client = &http.Client{Transport: panickingTransport{}}

	func() {
		defer func() {
			if recover() == nil {
				t.Error("Invoke did not panic")
			}
		}()

		svc.Invoke(httptest.NewRecorder(), invokeRequest(t, "panicking", ""))
	}()

	if held := len(svc.async.gate("panicking")); held != 0 {
		t.Errorf("gate is still held")
	}
}

func TestEndpointDeliverer_PanicReleasesTheGate(t *testing.T) {
	t.Parallel()

	gate := newInvokeGate()
	deliverer := &endpointDeliverer{
		client:   &http.Client{Transport: panickingTransport{}},
		endpoint: "http://127.0.0.1:0/invoke",
		gate:     gate,
	}

	func() {
		defer func() {
			if recover() == nil {
				t.Error("deliver did not panic")
			}
		}()

		deliverer.deliver(t.Context(), "fn", []byte(`{}`))
	}()

	if held := len(gate); held != 0 {
		t.Errorf("gate is still held")
	}
}
