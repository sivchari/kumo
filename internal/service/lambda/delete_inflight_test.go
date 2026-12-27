package lambda

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"testing/synctest"
	"time"
)

// recordingTransport accepts every request and sends its host to the channel.
type recordingTransport chan string

func (r recordingTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	r <- req.URL.Host

	return &http.Response{StatusCode: http.StatusOK, Body: http.NoBody}, nil
}

// hosts returns the hosts of the requests made so far.
func (r recordingTransport) hosts() []string {
	var hosts []string

	for len(r) > 0 {
		hosts = append(hosts, <-r)
	}

	return hosts
}

// recreate deletes fn and creates it again with the InvokeEndpoint.
func recreate(t *testing.T, svc *Service, fn, endpoint string) {
	t.Helper()

	deleteFunction(t, svc, fn)

	if _, err := svc.storage.CreateFunction(t.Context(), &CreateFunctionRequest{
		FunctionName: fn, Role: testRoleARN, InvokeEndpoint: endpoint,
	}); err != nil {
		t.Fatalf("CreateFunction: %v", err)
	}
}

// A handler is not polling while it processes an invocation. It backs the
// function all the same, also one recreated meanwhile.
func TestDeleteFunction_KeepsABusyHandler(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		svc := newInvokeTestService(t, "busy", "")
		ctx, cancel := context.WithCancel(t.Context())
		release := make(chan struct{})
		handled := make(chan string, 8)

		defer cancel()

		go func() {
			for {
				inv, err := svc.broker.next(ctx, "busy")
				if err != nil {
					return
				}

				handled <- string(inv.payload)

				<-release
				svc.broker.respond("busy", inv.id, []byte(`{}`), false)
			}
		}()

		synctest.Wait()

		first := httptest.NewRecorder()
		go svc.Invoke(first, invokeRequest(t, "busy", ""))

		synctest.Wait()
		recreate(t, svc, "busy", "")

		event := httptest.NewRecorder()
		svc.Invoke(event, invokeRequest(t, "busy", "Event"))

		second := httptest.NewRecorder()
		go svc.Invoke(second, invokeRequest(t, "busy", ""))

		synctest.Wait()
		close(release)
		synctest.Wait()

		if event.Code != http.StatusAccepted || second.Code != http.StatusOK {
			t.Errorf("Event = %d, sync = %d %s; want 202 and 200", event.Code, second.Code, second.Body)
		}

		if got := len(handled); got != 3 {
			t.Errorf("handler received %d invocations, want 3", got)
		}
	})
}

// takeOne has a handler pick up one invocation of fn and leave it unanswered.
func takeOne(t *testing.T, b *runtimeBroker, fn string, timeout time.Duration) *runtimeInvocation {
	t.Helper()

	go func() {
		_, _ = b.invoke(t.Context(), fn, []byte(`{}`), time.Minute, timeout)
	}()

	inv, err := b.next(t.Context(), fn)
	if err != nil {
		t.Fatalf("next: %v", err)
	}

	return inv
}

func TestDeleteFunction_BusyHandlerRegistration(t *testing.T) {
	t.Parallel()

	const timeout = 10 * time.Second

	// Between its response and its next poll the handler is still there.
	t.Run("answered", func(t *testing.T) {
		t.Parallel()

		synctest.Test(t, func(t *testing.T) {
			svc := newInvokeTestService(t, "fn", "")
			inv := takeOne(t, svc.broker, "fn", timeout)

			deleteFunction(t, svc, "fn")
			svc.broker.respond("fn", inv.id, nil, false)

			if !svc.broker.registered("fn") {
				t.Error("handler that answered is not registered")
			}
		})
	})

	// Past the deadline it was given, a handler that did not answer is gone.
	t.Run("never answered", func(t *testing.T) {
		t.Parallel()

		synctest.Test(t, func(t *testing.T) {
			svc := newInvokeTestService(t, "fn", "")
			takeOne(t, svc.broker, "fn", timeout)

			deleteFunction(t, svc, "fn")

			if !svc.broker.registered("fn") {
				t.Error("busy handler is not registered")
			}

			time.Sleep(timeout + time.Second)

			if svc.broker.registered("fn") {
				t.Error("handler is registered past its deadline")
			}
		})
	})
}

// An invocation is one of the function that exists once its body has arrived.
func TestInvoke_ResolvesTheFunctionAfterTheBody(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		svc := newInvokeTestService(t, "slow", "http://old.invalid")
		requests := make(recordingTransport, 8)
		svc.async.client = &http.Client{Transport: requests}

		body, writer := io.Pipe()
		req := httptest.NewRequestWithContext(t.Context(), http.MethodPost,
			"/2015-03-31/functions/slow/invocations", body)
		req.Header.Set("X-Amz-Invocation-Type", "Event")

		done := make(chan struct{})

		go func() {
			defer close(done)

			svc.Invoke(httptest.NewRecorder(), req)
		}()

		synctest.Wait()
		recreate(t, svc, "slow", "http://new.invalid")

		if _, err := writer.Write([]byte(`{}`)); err != nil {
			t.Fatal(err)
		}

		_ = writer.Close()

		<-done
		synctest.Wait()

		if got := requests.hosts(); !slices.Equal(got, []string{"new.invalid"}) {
			t.Errorf("event delivered to %v, want the new function only", got)
		}
	})
}

// An event waiting for its turn at the endpoint is dropped with its function.
func TestDeleteFunction_DropsAnEventWaitingForTheEndpoint(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		svc := newInvokeTestService(t, "gated", "http://endpoint.invalid")
		requests := make(recordingTransport, 8)
		svc.async.client = &http.Client{Transport: requests}

		// As a synchronous invocation in flight does.
		gate := svc.async.gate("gated")
		if !gate.acquire(t.Context()) {
			t.Fatal("gate not acquired")
		}

		svc.Invoke(httptest.NewRecorder(), invokeRequest(t, "gated", "Event"))
		synctest.Wait()

		deleteFunction(t, svc, "gated")
		gate.release()
		synctest.Wait()

		if got := requests.hosts(); len(got) != 0 {
			t.Errorf("event of a deleted function delivered to %v", got)
		}

		if len(gate) != 0 {
			t.Error("gate is still held")
		}
	})
}
