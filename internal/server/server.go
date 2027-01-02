// Package server provides the HTTP server for kumo.
package server

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/sivchari/kumo/internal/initdir"
	"github.com/sivchari/kumo/internal/panics"
	"github.com/sivchari/kumo/internal/service"
)

// Config holds the server configuration.
type Config struct {
	Host     string
	Port     int
	LogLevel slog.Level
	InitDir  string // Directory containing init scripts to execute on startup
}

// DefaultConfig returns the default server configuration.
// KUMO_HOST and KUMO_PORT override the bind address when set; an
// unparseable KUMO_PORT is ignored and the default port is kept.
// KUMO_LOG_LEVEL (debug|info|warn|error) overrides the default INFO level —
// useful when benchmarking, where per-request INFO logs dominate CPU.
func DefaultConfig() Config {
	host, port := service.EnvListenAddress()

	return Config{
		Host:     host,
		Port:     port,
		LogLevel: parseLogLevel(os.Getenv("KUMO_LOG_LEVEL"), slog.LevelInfo),
		InitDir:  os.Getenv("KUMO_INIT_DIR"),
	}
}

func parseLogLevel(s string, def slog.Level) slog.Level {
	switch strings.ToLower(s) {
	case "debug":
		return slog.LevelDebug
	case "info":
		return slog.LevelInfo
	case "warn", "warning":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return def
	}
}

// Server is the main HTTP server for kumo.
type Server struct {
	config          Config
	router          *Router
	registry        *service.Registry
	jsonDispatcher  *JSONProtocolDispatcher
	queryDispatcher *QueryProtocolDispatcher
	cborDispatcher  *CBORProtocolDispatcher
	logger          *slog.Logger
	server          *http.Server
	running         runningRequests
}

// wiring connects the services to each other once. They live as long as the
// process and every server shares them, so connecting them again for a later
// server would write what the work of an earlier one may be reading.
var wiring sync.Once

// wireServices connects the services of registry that call each other.
func wireServices(registry *service.Registry) {
	wireSNStoSQS(registry)
	wireS3toSQS(registry)
	wireS3toLambda(registry)
	wireSNStoLambda(registry)
	wireS3toSNS(registry)
	wireCloudWatchToSNS(registry)
	wireRDStoEC2(registry)
	wireELBv2toEC2(registry)
	wireEC2toSSM(registry)
	wireS3ControlToS3(registry)
	wireDynamoDBToS3(registry)
	wireGlueToS3(registry)
	wireACMPCAToS3(registry)
	wireACMToACMPCA(registry)
	wireEventBridgeToSNS(registry)
	wireEventBridgeToSFN(registry)
	wireEventBridgeToSQS(registry)
	wireEventBridgeToLambda(registry)
	wireEventBridgeToKinesis(registry)
	wireS3toEventBridge(registry)
	wireKinesisToLambda(registry)
	wireBudgetsActions(registry)
	wireAutoScaling(registry)
	wireECS(registry)
	wireRAMToOrganizations(registry)
	wireLambdaToECR(registry)
	wireLogsFilters(registry)
	wireFirehose(registry)
}

// New creates a new server with the given configuration.
// Services registered via init() are automatically loaded.
func New(config Config) *Server {
	logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{
		Level: config.LogLevel,
	}))

	registry := service.NewRegistry()
	router := NewRouter(logger)
	jsonDispatcher := NewJSONProtocolDispatcher()
	queryDispatcher := NewQueryProtocolDispatcher()
	cborDispatcher := NewCBORProtocolDispatcher()

	srv := &Server{
		config:          config,
		router:          router,
		registry:        registry,
		jsonDispatcher:  jsonDispatcher,
		queryDispatcher: queryDispatcher,
		cborDispatcher:  cborDispatcher,
		logger:          logger,
	}

	for _, svc := range service.Services() {
		srv.RegisterService(svc)
	}

	// Cross-service wiring (must happen after all services are registered).
	wiring.Do(func() { wireServices(registry) })

	hasJSONServices := len(jsonDispatcher.handlers) > 0
	hasQueryServices := len(queryDispatcher.handlers) > 0

	if hasJSONServices || hasQueryServices {
		router.HandleFunc("POST", "/", srv.unifiedDispatcher)
		logger.Debug("registered unified protocol dispatcher for POST /")
	}

	hasCBORServices := len(cborDispatcher.handlers) > 0
	if hasCBORServices {
		router.HandleFunc("POST", "/service/{serviceName}/operation/{operationName}", srv.cborDispatcher.ServeHTTP)
		logger.Debug("registered CBOR protocol dispatcher for POST /service/*/operation/*")
	}

	return srv
}

// unifiedDispatcher routes requests to JSON or Query protocol handlers based on Content-Type.
func (s *Server) unifiedDispatcher(w http.ResponseWriter, r *http.Request) {
	// Parse media type per RFC 2045 (e.g. "application/x-www-form-urlencoded; charset=utf-8").
	mediaType, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))

	// Query protocol uses form-urlencoded.
	if mediaType == "application/x-www-form-urlencoded" {
		s.queryDispatcher.ServeHTTP(w, r)

		return
	}

	// Default to JSON protocol.
	s.jsonDispatcher.ServeHTTP(w, r)
}

// Registry returns the service registry.
func (s *Server) Registry() *service.Registry {
	return s.registry
}

// Router returns the router.
func (s *Server) Router() *Router {
	return s.router
}

// RegisterService registers a service with the server.
func (s *Server) RegisterService(svc service.Service) {
	s.registry.Register(svc)

	if sigSvc, ok := svc.(service.SigV4Service); ok {
		svc.RegisterRoutes(s.router.ScopedRouter(sigSvc.SigningName()))
		s.logger.Debug("registered SigV4 scoped routes", "name", svc.Name(), "signing_name", sigSvc.SigningName())
	} else {
		svc.RegisterRoutes(s.router)
	}

	if jsonSvc, ok := svc.(service.JSONProtocolService); ok {
		s.jsonDispatcher.Register(jsonSvc.TargetPrefix(), jsonSvc.DispatchAction)
		s.logger.Debug("registered JSON protocol service", "name", svc.Name(), "prefix", jsonSvc.TargetPrefix())
	}

	if execSvc, ok := svc.(service.ExecuteAPIHandler); ok {
		s.router.AddExecuteAPIHandler(execSvc.HandleExecuteAPI)
		s.logger.Debug("registered execute-api handler", "name", svc.Name())
	}

	if urlSvc, ok := svc.(service.FunctionURLHandler); ok {
		s.router.AddFunctionURLHandler(urlSvc.HandleFunctionURL)
		s.logger.Debug("registered function URL handler", "name", svc.Name())
	}

	if linkSvc, ok := svc.(service.LinkActionService); ok {
		for _, action := range linkSvc.LinkActions() {
			s.router.AddLinkActionHandler(action, linkSvc.HandleLinkAction)
		}

		s.logger.Debug("registered link action handler", "name", svc.Name())
	}

	if querySvc, ok := svc.(service.QueryProtocolService); ok {
		s.queryDispatcher.Register(querySvc.TargetPrefix(), querySvc.DispatchAction)

		if owner, ok := svc.(service.QueryResourceOwner); ok {
			s.queryDispatcher.RegisterResourceOwner(querySvc.ServiceIdentifier(), owner)
		}

		for _, action := range querySvc.Actions() {
			s.queryDispatcher.RegisterAction(action, querySvc.TargetPrefix(), querySvc.ServiceIdentifier(), querySvc.DispatchAction)
		}

		s.logger.Debug("registered Query protocol service",
			"name", svc.Name(),
			"prefix", querySvc.TargetPrefix(),
			"identifier", querySvc.ServiceIdentifier(),
		)
	}

	if cborSvc, ok := svc.(service.CBORProtocolService); ok {
		s.cborDispatcher.Register(cborSvc.ServiceName(), cborSvc.DispatchCBORAction)
		s.logger.Debug("registered CBOR protocol service", "name", svc.Name(), "serviceName", cborSvc.ServiceName())
	}

	s.logger.Info("registered service", "name", svc.Name())
}

// Addr returns the server address.
func (s *Server) Addr() string {
	return fmt.Sprintf("%s:%d", s.config.Host, s.config.Port)
}

// Handler returns the HTTP handler for the server.
// This can be used with httptest.NewServer for in-process testing.
func (s *Server) Handler() http.Handler {
	return s.router
}

// Start starts the HTTP server. It accepts an optional readyCh channel that will be
// closed once the server is listening and ready to accept connections.
func (s *Server) Start(readyCh ...chan struct{}) error {
	s.server = s.newHTTPServer(s.router)

	s.logger.Info("starting kumo server", "addr", s.Addr())

	// Optional pprof endpoint (KUMO_PPROF=1).
	startPprofServer(s.logger)

	for _, name := range s.registry.Names() {
		s.logger.Info("service available", "name", name)
	}

	ln, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", s.Addr())
	if err != nil {
		return fmt.Errorf("failed to listen on %s: %w", s.Addr(), err)
	}

	// Publish the bound address before readiness so self-calls never see a
	// stale one; services resolve it lazily via service.BaseURL.
	if err := service.SetListenAddress(ln.Addr().String()); err != nil {
		s.logger.Warn("failed to publish listen address for self-calls", "error", err)
	}

	s.startServices()

	// Signal that the server is ready to accept connections.
	if len(readyCh) > 0 && readyCh[0] != nil {
		close(readyCh[0])
	}

	if err := s.server.Serve(ln); err != nil {
		return fmt.Errorf("failed to start server: %w", err)
	}

	return nil
}

// newHTTPServer returns the server that Start runs. Its requests learn through
// service.WaitingContext that it stops.
func (s *Server) newHTTPServer(handler http.Handler) *http.Server {
	stop, cancel := context.WithCancel(context.Background())
	srv := &http.Server{
		Handler:           s.running.track(handler),
		ReadHeaderTimeout: 10 * time.Second,
		BaseContext: func(net.Listener) context.Context {
			return service.WithStop(context.Background(), stop)
		},
	}
	srv.RegisterOnShutdown(cancel)

	// AWS SDKs that stream, such as the asynchronous Kinesis client of Java,
	// speak HTTP/2 to a plain endpoint from the first byte.
	srv.Protocols = new(http.Protocols)
	srv.Protocols.SetHTTP1(true)
	srv.Protocols.SetUnencryptedHTTP2(true)

	return srv
}

// startServices starts the background work of the services that have any.
func (s *Server) startServices() {
	for _, svc := range s.registry.All() {
		if starter, ok := svc.(service.Starter); ok {
			starter.Start()
		}
	}
}

// stopServices cuts short the background work of the services that have any.
func (s *Server) stopServices() {
	for _, svc := range s.registry.All() {
		if starter, ok := svc.(service.Starter); ok {
			starter.Stop()
		}
	}
}

// Shutdown gracefully shuts down the server: requests that wait are answered at
// once, those in progress are given requestTimeout to finish, background work
// is drained and the services are closed, which saves their state. A request
// that had to be cut off is logged; the error reports the services that could
// not be closed, whose state is then not saved.
func (s *Server) Shutdown(ctx context.Context) error {
	s.logger.Info("shutting down server")

	// Background work calls back into kumo, which is about to refuse it.
	s.stopServices()

	// Requests end first so that no handler mutates state after the final
	// snapshot. Persistence is debounced (see internal/storage), so a mutation
	// that lands after Close would be lost on exit.
	s.stopRequests(ctx)
	s.drainServices(ctx)

	return s.closeServices()
}

// docker stop kills a container after ten seconds, and what is not closed by
// then is not saved. The requests and the drain have their own limits, which
// leave time to close: the services close at once, and none waits for more than
// a second before it saves.
const (
	requestTimeout = 2 * time.Second
	drainTimeout   = 5 * time.Second
)

// When the stages of the drain have to end, counted from its start: a stage that
// ends early leaves its time to the next. Senders write to kumo's own memory, so
// they need little; the two stages after them call out, to API destinations,
// subscribed http endpoints and invoke endpoints, and share the rest, with no
// less than 1.5s each.
const (
	sendersEnd = 2 * time.Second
	routersEnd = 3500 * time.Millisecond
)

// stopRequests stops accepting requests and waits for those in progress, for no
// longer than requestTimeout. The connections of those still running are then
// closed, which ends their context.
func (s *Server) stopRequests(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()

	err := s.server.Shutdown(ctx)
	if err == nil {
		return
	}

	// Shutdown also waits for connections that have sent no request yet.
	if cut := s.running.list(); len(cut) > 0 {
		s.logger.Warn("shutdown cut off requests that did not finish", "count", len(cut), "requests", cut, "error", err)
	}

	if err := s.server.Close(); err != nil {
		s.logger.Warn("failed to close the server", "error", err)
	}
}

// closeServices closes the services at once, so that one that waits for its
// background work does not hold up the save of another.
func (s *Server) closeServices() error {
	services := s.registry.All()
	errs := make([]error, len(services))

	var wg sync.WaitGroup

	for i, svc := range services {
		if c, ok := svc.(io.Closer); ok {
			wg.Go(func() { errs[i] = s.closeService(svc.Name(), c) })
		}
	}

	wg.Wait()

	return errors.Join(errs...)
}

// drainServices waits for the background work that writes to other services,
// which has to end before any of them is closed and saves nothing more. The
// stages are drained one after another, all within drainTimeout.
func (s *Server) drainServices(ctx context.Context) {
	start := time.Now()

	ctx, cancel := context.WithDeadline(ctx, start.Add(drainTimeout))
	defer cancel()

	stages := make(map[service.DrainStage]map[string]service.Drainer)

	for _, svc := range s.registry.All() {
		d, ok := svc.(service.Drainer)
		if !ok {
			continue
		}

		stage := service.DrainSenders
		if staged, ok := svc.(service.StagedDrainer); ok {
			stage = staged.DrainStage()
		}

		if stages[stage] == nil {
			stages[stage] = make(map[string]service.Drainer)
		}

		stages[stage][svc.Name()] = d
	}

	var apart sync.WaitGroup

	apart.Go(func() { s.drainAtOnce(ctx, stages[service.DrainApart]) })

	s.drainStage(ctx, start.Add(sendersEnd), stages[service.DrainSenders])
	s.drainStage(ctx, start.Add(routersEnd), stages[service.DrainRouters])
	s.drainAtOnce(ctx, stages[service.DrainReceivers])
	apart.Wait()
}

// drainStage drains the services of a stage, which has to end by end.
func (s *Server) drainStage(ctx context.Context, end time.Time, drainers map[string]service.Drainer) {
	ctx, cancel := context.WithDeadline(ctx, end)
	defer cancel()

	s.drainAtOnce(ctx, drainers)
}

// drainAtOnce drains the services at once, so that each has all of the time ctx
// leaves.
func (s *Server) drainAtOnce(ctx context.Context, drainers map[string]service.Drainer) {
	var wg sync.WaitGroup

	for name, d := range drainers {
		wg.Go(func() { s.drainService(ctx, name, d) })
	}

	wg.Wait()
}

// drainService drains a service and logs what did not finish. A panic is logged
// too, so that it does not end the shutdown.
func (s *Server) drainService(ctx context.Context, name string, d service.Drainer) {
	defer panics.Recover("server: draining a service panicked", "service", name)

	if err := d.Drain(ctx); err != nil {
		s.logger.Warn("background work did not finish before shutdown", "service", name, "error", err)
	}
}

// closeService closes a service and logs why it could not. A panic is an error
// too, so that it does not stop the others from saving their state.
func (s *Server) closeService(name string, c io.Closer) error {
	var err error

	if panicked := panics.Run(func() { err = c.Close() }, "server: closing a service panicked", "service", name); panicked != nil {
		err = panicked
	}

	if err == nil {
		return nil
	}

	s.logger.Error("failed to save snapshot", "service", name, "error", err)

	return fmt.Errorf("failed to close %s: %w", name, err)
}

// Run starts the server and handles graceful shutdown.
func (s *Server) Run() error {
	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, syscall.SIGINT, syscall.SIGTERM)

	errChan := make(chan error, 1)

	readyCh := make(chan struct{})

	go func() {
		if err := s.Start(readyCh); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errChan <- err
		}
	}()

	select {
	case <-readyCh:
		s.runInitScripts()
	case err := <-errChan:
		return fmt.Errorf("server error: %w", err)
	}

	select {
	case sig := <-sigChan:
		s.logger.Info("received signal", "signal", sig)
	case err := <-errChan:
		return fmt.Errorf("server error: %w", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	return s.Shutdown(ctx)
}

// runInitScripts executes init scripts from the configured directory.
func (s *Server) runInitScripts() {
	if s.config.InitDir == "" {
		return
	}

	s.logger.Info("running init scripts", "dir", s.config.InitDir)

	go func() {
		defer panics.Recover("server: init scripts panicked", "dir", s.config.InitDir)

		ctx := context.Background()
		if err := initdir.Run(ctx, s.config.InitDir, s.logger); err != nil {
			s.logger.Error("failed to run init scripts", "error", err)
		}
	}()
}
