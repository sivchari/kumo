package lambda

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

// The retries of an asynchronous invocation are those set for what the caller
// named: an alias has its own, and $LATEST's do not cover it.
func TestInvoke_EventFollowsMaximumRetryAttempts(t *testing.T) {
	t.Parallel()

	var attempts atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		attempts.Add(1)
		w.WriteHeader(http.StatusInternalServerError)
	}))
	t.Cleanup(srv.Close)

	svc := newInvokeTestService(t, "fn", srv.URL)
	svc.async.initialBackoff = time.Millisecond

	if _, err := svc.storage.PublishVersion(t.Context(), "fn", &PublishVersionRequest{}); err != nil {
		t.Fatal(err)
	}

	if _, err := svc.storage.CreateAlias(t.Context(), "fn", &CreateAliasRequest{Name: "live", FunctionVersion: "1"}); err != nil {
		t.Fatal(err)
	}

	attemptsOf := func(functionName string) int32 {
		attempts.Store(0)

		if err := svc.InvokeAsync(t.Context(), functionName, []byte(`{}`)); err != nil {
			t.Fatal(err)
		}

		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()

		if err := svc.async.await(ctx); err != nil {
			t.Fatal(err)
		}

		return attempts.Load()
	}

	none := 0
	if _, err := svc.storage.PutFunctionEventInvokeConfig(t.Context(), "fn",
		&FunctionEventInvokeSettings{MaximumRetryAttempts: &none}); err != nil {
		t.Fatal(err)
	}

	for functionName, want := range map[string]int32{"fn": 1, "fn:live": 3} {
		if got := attemptsOf(functionName); got != want {
			t.Errorf("attempts of %s = %d, want %d", functionName, got, want)
		}
	}
}

// An event older than its maximum age is dropped, the ones still waiting behind
// another included.
func TestAsyncDispatcher_MaximumEventAge(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		d := newAsyncDispatcher()
		head := &scriptedDeliverer{results: []deliveryResult{asyncSystemError}}
		behind := &scriptedDeliverer{results: []deliveryResult{asyncDelivered}}
		age := 60
		settings := withSettings(FunctionEventInvokeSettings{MaximumEventAgeInSeconds: &age})
		started := time.Now()

		d.enqueue("fn", head, []byte(`{}`), settings)
		d.enqueue("fn", behind, []byte(`{}`), settings)

		time.Sleep(time.Hour)
		synctest.Wait()

		times := head.attempts()
		if len(times) == 0 {
			t.Fatal("the first event was not attempted")
		}

		if last := times[len(times)-1].Sub(started); last > time.Minute {
			t.Errorf("last attempt %v after the event, want none past its age of 1m", last)
		}

		if got := len(behind.attempts()); got != 0 {
			t.Errorf("attempts of the event that aged while waiting = %d, want 0", got)
		}

		d.close()
	})
}
