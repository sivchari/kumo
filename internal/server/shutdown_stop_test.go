package server

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/sivchari/kumo/internal/service"
)

// pipeListener serves connections made in memory, on which synctest can wait.
type pipeListener struct {
	conns  chan net.Conn
	closed chan struct{}
	once   sync.Once
}

func (l *pipeListener) Accept() (net.Conn, error) {
	select {
	case conn := <-l.conns:
		return conn, nil
	case <-l.closed:
		return nil, net.ErrClosed
	}
}

func (l *pipeListener) Close() error {
	l.once.Do(func() { close(l.closed) })

	return nil
}

func (l *pipeListener) Addr() net.Addr { return &net.TCPAddr{} }

func (l *pipeListener) dial(context.Context, string, string) (net.Conn, error) {
	client, server := net.Pipe()

	select {
	case l.conns <- server:
		return client, nil
	case <-l.closed:
		return nil, net.ErrClosed
	}
}

// failingService cannot save its state when the server closes it.
type failingService struct {
	closingService

	err error
}

func (s *failingService) Close() error { return s.err }

// newStoppingServer returns a server that holds services only.
func newStoppingServer(services ...service.Service) *Server {
	registry := service.NewRegistry()
	for _, svc := range services {
		registry.Register(svc)
	}

	return &Server{registry: registry, logger: slog.New(slog.DiscardHandler)}
}

// serve serves handler with srv on a listener in memory.
func serve(t *testing.T, srv *Server, handler http.Handler) *pipeListener {
	t.Helper()

	ln := &pipeListener{conns: make(chan net.Conn), closed: make(chan struct{})}
	srv.server = srv.newHTTPServer(handler)
	served := make(chan error, 1)

	go func() { served <- srv.server.Serve(ln) }()

	t.Cleanup(func() {
		if err := srv.server.Close(); err != nil {
			t.Errorf("Close() error = %v", err)
		}

		if err := <-served; !errors.Is(err, http.ErrServerClosed) {
			t.Errorf("Serve() error = %v", err)
		}
	})

	return ln
}

// request serves handler with srv and sends it a request. The returned channel
// gets the status of the response, or 0 if there was none.
func request(t *testing.T, srv *Server, handler http.HandlerFunc) <-chan int {
	t.Helper()

	ln := serve(t, srv, handler)

	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://kumo.test/", http.NoBody)
	if err != nil {
		t.Fatalf("NewRequestWithContext() error = %v", err)
	}

	client := &http.Client{Transport: &http.Transport{DialContext: ln.dial, DisableKeepAlives: true}}
	answered := make(chan int, 1)

	go func() {
		resp, err := client.Do(req)
		if err != nil {
			answered <- 0

			return
		}

		if err := resp.Body.Close(); err != nil {
			t.Errorf("Body.Close() error = %v", err)
		}

		answered <- resp.StatusCode
	}()

	synctest.Wait()

	return answered
}

// shutdown shuts srv down with the time Run gives it.
func shutdown(t *testing.T, srv *Server) error {
	t.Helper()

	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()

	return srv.Shutdown(ctx)
}

// waitingHandler answers once its wait ends, as a long poll does.
func waitingHandler(w http.ResponseWriter, r *http.Request) {
	waiting, stopWaiting := service.WaitingContext(r.Context())
	defer stopWaiting()

	<-waiting.Done()
	w.WriteHeader(http.StatusNoContent)
}

func TestShutdown_AnswersWaitingRequests(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		srv := newStoppingServer()
		answered := request(t, srv, waitingHandler)
		start := time.Now()

		if err := shutdown(t, srv); err != nil {
			t.Fatalf("Shutdown() error = %v", err)
		}

		if elapsed := time.Since(start); elapsed >= time.Second {
			t.Errorf("stopped after %s, want at once", elapsed)
		}

		if status := <-answered; status != http.StatusNoContent {
			t.Errorf("status = %d, want %d", status, http.StatusNoContent)
		}
	})
}

func TestShutdown_LetsRequestsInProgressFinish(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		srv := newStoppingServer()
		answered := request(t, srv, func(w http.ResponseWriter, r *http.Request) {
			select {
			case <-time.After(time.Second):
				w.WriteHeader(http.StatusNoContent)
			case <-r.Context().Done():
				w.WriteHeader(http.StatusServiceUnavailable)
			}
		})

		if err := shutdown(t, srv); err != nil {
			t.Fatalf("Shutdown() error = %v", err)
		}

		if status := <-answered; status != http.StatusNoContent {
			t.Errorf("status = %d, want %d", status, http.StatusNoContent)
		}
	})
}

// A request that does not finish may not keep the services from closing. With
// everything saved, cutting it off is no failure of the stop.
func TestShutdown_CutsOffARequestThatDoesNotFinish(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		var (
			closedAfter time.Duration
			log         bytes.Buffer
		)

		start := time.Now()
		srv := newStoppingServer(&closingService{name: "a", close: func() { closedAfter = time.Since(start) }})
		srv.logger = slog.New(slog.NewTextHandler(&log, nil))
		ended := false

		request(t, srv, func(_ http.ResponseWriter, r *http.Request) {
			<-r.Context().Done()

			ended = true
		})

		if err := shutdown(t, srv); err != nil {
			t.Errorf("Shutdown() error = %v", err)
		}

		if closedAfter != 2*time.Second {
			t.Errorf("closed after %s, want 2s", closedAfter)
		}

		for _, want := range []string{"level=WARN", "count=1", "GET /"} {
			if !strings.Contains(log.String(), want) {
				t.Errorf("log = %q, want it to contain %q", log.String(), want)
			}
		}

		synctest.Wait()

		if !ended {
			t.Error("the request is still running")
		}
	})
}

// Shutdown also waits for a connection that has sent no request yet, which is
// no request cut off.
func TestShutdown_DoesNotWarnAboutAConnectionWithoutARequest(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		var log bytes.Buffer

		srv := newStoppingServer()
		srv.logger = slog.New(slog.NewTextHandler(&log, nil))
		ln := serve(t, srv, http.NotFoundHandler())

		conn, err := ln.dial(t.Context(), "", "")
		if err != nil {
			t.Fatalf("dial() error = %v", err)
		}

		synctest.Wait()

		if err := shutdown(t, srv); err != nil {
			t.Errorf("Shutdown() error = %v", err)
		}

		if strings.Contains(log.String(), "level=WARN") {
			t.Errorf("log = %q, want no warning", log.String())
		}

		if err := conn.Close(); err != nil {
			t.Errorf("Close() error = %v", err)
		}
	})
}

// A state that was not saved is the failure of a stop.
func TestShutdown_ReportsAFailedClose(t *testing.T) {
	t.Parallel()

	errSave := errors.New("disk full")
	srv := newStoppingServer(&failingService{closingService: closingService{name: "a"}, err: errSave})
	srv.server = srv.newHTTPServer(http.NotFoundHandler())

	if err := shutdown(t, srv); !errors.Is(err, errSave) {
		t.Errorf("Shutdown() error = %v, want %v", err, errSave)
	}
}

// The waits of the services as they close may not add up.
func TestShutdown_ClosesServicesAtOnce(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		wait := func() { <-time.After(time.Second) }
		srv := newStoppingServer(
			&closingService{name: "a", close: wait},
			&closingService{name: "b", close: wait},
		)
		srv.server = srv.newHTTPServer(http.NotFoundHandler())
		start := time.Now()

		if err := srv.Shutdown(context.WithoutCancel(t.Context())); err != nil {
			t.Fatalf("Shutdown() error = %v", err)
		}

		if elapsed := time.Since(start); elapsed != time.Second {
			t.Errorf("closed after %s, want 1s", elapsed)
		}
	})
}

// docker stop kills a container after ten seconds, whatever is still running.
func TestShutdown_FitsDockerStop(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		wait := func() { <-time.After(time.Second) }
		srv := newStoppingServer(
			&drainingService{
				closingService: closingService{name: "a", close: wait},
				drain:          func(ctx context.Context) { <-ctx.Done() },
			},
			&closingService{name: "b", close: wait},
		)
		request(t, srv, func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() })

		start := time.Now()

		if err := shutdown(t, srv); err != nil {
			t.Errorf("Shutdown() error = %v", err)
		}

		if elapsed := time.Since(start); elapsed >= 10*time.Second {
			t.Errorf("stopped after %s, want less than 10s", elapsed)
		}
	})
}
