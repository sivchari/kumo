package httpclient_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/sivchari/kumo/internal/httpclient"
)

// No test here runs in parallel: the switch is that of the whole process.

func TestNewSwitchableTransport_KeepsConnectionsUnlessToldNot(t *testing.T) {
	var opened, closing atomic.Int32

	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		if r.Close {
			closing.Add(1)
		}
	}))
	srv.Config.ConnState = func(_ net.Conn, state http.ConnState) {
		if state == http.StateNew {
			opened.Add(1)
		}
	}
	srv.Start()
	t.Cleanup(srv.Close)

	// Made before the switch is turned, as the clients of the services are.
	client := &http.Client{Transport: httpclient.NewSwitchableTransport(httpclient.NewTransport())}
	twice := func(wantOpened, wantClosing int32) {
		t.Helper()

		for range 2 {
			if _, err := getBody(t.Context(), client, srv.URL); err != nil {
				t.Fatal(err)
			}
		}

		if opened.Load() != wantOpened || closing.Load() != wantClosing {
			t.Errorf("connections = %d, requests asking to close = %d, want %d and %d",
				opened.Load(), closing.Load(), wantOpened, wantClosing)
		}
	}

	twice(1, 0)

	restore := httpclient.UseConnectionsOnce()
	t.Cleanup(restore)

	twice(3, 2)
	restore()
	// The connection kept before is used again.
	twice(3, 2)
	client.CloseIdleConnections()
	twice(4, 2)
}

// The client reports a timeout of the transport as one in either mode, and the
// settings of the pool hold for a connection used once too.
func TestNewSwitchableTransport_ReportsATimeout(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		<-release
	}))
	t.Cleanup(srv.Close)
	t.Cleanup(func() { close(release) })

	pooled := httpclient.NewTransport()
	pooled.ResponseHeaderTimeout = 10 * time.Millisecond
	client := &http.Client{Transport: httpclient.NewSwitchableTransport(pooled)}
	timedOut := func(mode string) {
		t.Helper()

		_, err := getBody(t.Context(), client, srv.URL)

		var urlErr *url.Error
		if !errors.As(err, &urlErr) || !urlErr.Timeout() {
			t.Errorf("%s: err = %v, want a timeout", mode, err)
		}
	}

	timedOut("kept connections")
	t.Cleanup(httpclient.UseConnectionsOnce())
	timedOut("connections used once")
}

// A client lives as long as the process, which may use it inside a
// testing/synctest bubble. The bubble has to end all the same.
func TestNewSwitchableTransport_LeavesNoConnectionInABubble(t *testing.T) {
	t.Cleanup(httpclient.UseConnectionsOnce())

	tests := []struct {
		name string
		body string
	}{
		{name: "response with a body", body: "ok"},
		{name: "response without a body"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, _ = io.WriteString(w, tt.body)
			}))
			t.Cleanup(srv.Close)

			client := &http.Client{Transport: httpclient.NewSwitchableTransport(httpclient.NewTransport())}
			get := func(t *testing.T) {
				t.Helper()

				if got, err := getBody(t.Context(), client, srv.URL); err != nil || got != tt.body {
					t.Errorf("body = %q, %v, want %q", got, err, tt.body)
				}
			}

			synctest.Test(t, func(t *testing.T) {
				get(t)
				get(t)
			})

			get(t)
		})
	}
}

// A request under way outside of a bubble has nothing to do with the
// connections made inside of it.
func TestNewSwitchableTransport_RequestUnderWayOutsideABubble(t *testing.T) {
	t.Cleanup(httpclient.UseConnectionsOnce())

	arrived, release := make(chan struct{}), make(chan struct{})

	slow := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		close(arrived)
		<-release
	}))
	t.Cleanup(slow.Close)

	quick := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(quick.Close)

	client := &http.Client{Transport: httpclient.NewSwitchableTransport(httpclient.NewTransport())}
	outside := make(chan error, 1)

	go func() {
		_, err := getBody(context.Background(), client, slow.URL)
		outside <- err
	}()

	<-arrived

	synctest.Test(t, func(t *testing.T) {
		if _, err := getBody(t.Context(), client, quick.URL); err != nil {
			t.Error(err)
		}
	})

	close(release)

	if err := <-outside; err != nil {
		t.Error(err)
	}
}

// getBody returns the body of the response to a GET of url.
func getBody(ctx context.Context, client *http.Client, url string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, http.NoBody)
	if err != nil {
		return "", fmt.Errorf("new request: %w", err)
	}

	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("get: %w", err)
	}

	defer func() { _ = resp.Body.Close() }()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", fmt.Errorf("read body: %w", err)
	}

	return string(body), nil
}
