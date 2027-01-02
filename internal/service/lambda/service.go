package lambda

import (
	"fmt"
	"io"
	"math/rand/v2"
	"os"

	"github.com/sivchari/kumo/internal/service"
)

var (
	_ io.Closer       = (*Service)(nil)
	_ service.Starter = (*Service)(nil)
)

func init() {
	var opts []Option
	if dir := os.Getenv("KUMO_DATA_DIR"); dir != "" {
		opts = append(opts, WithDataDir(dir))
	}

	// An empty base URL follows the address the server listens on.
	service.Register(New(NewMemoryStorage("", opts...), ""))
}

// Service implements the Lambda service.
type Service struct {
	storage Storage
	baseURL string
	// invokeBaseURL overrides the endpoint used for in-process self-calls
	// (function URL -> Invoke); empty means BaseURL.
	invokeBaseURL string
	broker        *runtimeBroker
	async         *asyncDispatcher
	// draw picks, in [0,1), the version an invocation of a weighted alias
	// reaches.
	draw func() float64
	// images holds the container images of kumo's registry, if wired to it.
	images ImageResolver
	// streams polls the Kinesis streams of the event source mappings.
	streams *streamPoller
}

// New creates a new Lambda service. An empty baseURL resolves to
// service.BaseURL at use time.
func New(storage Storage, baseURL string) *Service {
	s := &Service{
		storage: storage,
		baseURL: baseURL,
		broker:  newRuntimeBroker(),
		async:   newAsyncDispatcher(),
		draw:    rand.Float64,
	}
	s.streams = &streamPoller{functionRole: s.functionRole, invoke: s.invokeAndWait}

	if store, ok := storage.(streamStore); ok {
		s.streams.store = store
	}

	return s
}

// Name returns the service name.
func (s *Service) Name() string {
	return "lambda"
}

// Storage returns the storage, through which other services of kumo look
// functions up.
func (s *Service) Storage() Storage {
	return s.storage
}

// BaseURL returns the kumo server base URL the service self-calls against.
func (s *Service) BaseURL() string {
	if s.baseURL != "" {
		return s.baseURL
	}

	return service.BaseURL()
}

// invokeURL returns the endpoint function URL requests invoke through.
func (s *Service) invokeURL() string {
	if s.invokeBaseURL != "" {
		return s.invokeBaseURL
	}

	return s.BaseURL()
}

// RegisterRoutes registers the AWS-faithful Lambda routes and the
// kumo-native Runtime API.
func (s *Service) RegisterRoutes(r service.Router) {
	s.registerAPIRoutes(r)

	// kumo-native Lambda Runtime API. A handler built with lambda.Start
	// connects here with AWS_LAMBDA_RUNTIME_API=<host>/_runtime/{functionName},
	// so an unmodified binary runs against kumo without external RIE.
	r.Handle("GET", "/_runtime/{functionName}/2018-06-01/runtime/invocation/next", s.RuntimeNext)
	r.Handle("POST", "/_runtime/{functionName}/2018-06-01/runtime/invocation/{requestId}/response", s.RuntimeResponse)
	r.Handle("POST", "/_runtime/{functionName}/2018-06-01/runtime/invocation/{requestId}/error", s.RuntimeError)
	r.Handle("POST", "/_runtime/{functionName}/2018-06-01/runtime/init/error", s.RuntimeInitError)

	// kumo-native: what GetFunction gives as Code.Location.
	r.Handle("GET", "/kumo/lambda/functions/{functionName}/versions/{version}/code", s.DownloadFunctionCode)
}

// SigningName returns the SigV4 credential scope service name for Lambda.
func (s *Service) SigningName() string {
	return "lambda"
}

// registerAPIRoutes registers the Lambda API routes.
func (s *Service) registerAPIRoutes(r service.Router) {
	r.Handle("POST", "/2015-03-31/functions", s.CreateFunction)
	r.Handle("GET", "/2015-03-31/functions", s.ListFunctions)
	r.Handle("GET", "/2015-03-31/functions/{functionName}", s.GetFunction)
	r.Handle("DELETE", "/2015-03-31/functions/{functionName}", s.DeleteFunction)
	r.Handle("PUT", "/2015-03-31/functions/{functionName}/code", s.UpdateFunctionCode)
	r.Handle("GET", "/2015-03-31/functions/{functionName}/configuration", s.GetFunctionConfiguration)
	r.Handle("PUT", "/2015-03-31/functions/{functionName}/configuration", s.UpdateFunctionConfiguration)
	r.Handle("POST", "/2015-03-31/functions/{functionName}/invocations", s.Invoke)
	r.Handle("POST", "/2015-03-31/event-source-mappings", s.CreateEventSourceMapping)
	r.Handle("GET", "/2015-03-31/event-source-mappings", s.ListEventSourceMappings)
	r.Handle("GET", "/2015-03-31/event-source-mappings/{uuid}", s.GetEventSourceMapping)
	r.Handle("PUT", "/2015-03-31/event-source-mappings/{uuid}", s.UpdateEventSourceMapping)
	r.Handle("DELETE", "/2015-03-31/event-source-mappings/{uuid}", s.DeleteEventSourceMapping)

	// terraform-provider-aws refresh endpoints. Required after
	// CreateFunction; without these the apply errors immediately on
	// the post-create read.
	r.Handle("GET", "/2015-03-31/functions/{functionName}/versions", s.ListVersionsByFunction)
	r.Handle("POST", "/2015-03-31/functions/{functionName}/versions", s.PublishVersion)
	r.Handle("GET", "/2015-03-31/functions/{functionName}/aliases", s.ListAliases)
	r.Handle("POST", "/2015-03-31/functions/{functionName}/aliases", s.CreateAlias)
	r.Handle("GET", "/2015-03-31/functions/{functionName}/aliases/{aliasName}", s.GetAlias)
	r.Handle("PUT", "/2015-03-31/functions/{functionName}/aliases/{aliasName}", s.UpdateAlias)
	r.Handle("DELETE", "/2015-03-31/functions/{functionName}/aliases/{aliasName}", s.DeleteAlias)
	r.Handle("GET", "/2015-03-31/functions/{functionName}/policy", s.GetPolicy)
	r.Handle("POST", "/2015-03-31/functions/{functionName}/policy", s.AddPermission)
	r.Handle("DELETE", "/2015-03-31/functions/{functionName}/policy/{statementId}", s.RemovePermission)
	r.Handle("GET", "/2020-06-30/functions/{functionName}/code-signing-config", s.GetFunctionCodeSigningConfig)
	r.Handle("GET", "/2019-09-25/functions/{functionName}/event-invoke-config/list", s.ListFunctionEventInvokeConfigs)
	r.Handle("PUT", "/2019-09-25/functions/{functionName}/event-invoke-config", s.PutFunctionEventInvokeConfig)
	r.Handle("POST", "/2019-09-25/functions/{functionName}/event-invoke-config", s.UpdateFunctionEventInvokeConfig)
	r.Handle("GET", "/2019-09-25/functions/{functionName}/event-invoke-config", s.GetFunctionEventInvokeConfig)
	r.Handle("DELETE", "/2019-09-25/functions/{functionName}/event-invoke-config", s.DeleteFunctionEventInvokeConfig)
	r.Handle("GET", "/2017-03-31/tags/{arn...}", s.ListTags)
	r.Handle("POST", "/2017-03-31/tags/{arn...}", s.TagResource)
	r.Handle("DELETE", "/2017-03-31/tags/{arn...}", s.UntagResource)

	s.registerFunctionURLRoutes(r)
}

// Start begins polling the event sources of the mappings.
func (s *Service) Start() {
	s.streams.start()
}

// Stop ends the polling of event sources and the waits on Runtime API handlers,
// which cannot reach kumo once it stops listening. The long poll of an idle
// handler would otherwise keep the server from shutting down, and so from
// closing its services.
func (s *Service) Stop() {
	s.streams.stop()
	s.broker.stop()
}

// Close stops the Runtime API waits and the async dispatcher, and saves the
// storage state if persistence is enabled.
func (s *Service) Close() error {
	s.Stop()
	s.async.close()

	if c, ok := s.storage.(io.Closer); ok {
		if err := c.Close(); err != nil {
			return fmt.Errorf("failed to close storage: %w", err)
		}
	}

	return nil
}

// Meta returns the service's documentation metadata.
func (s *Service) Meta() service.Meta {
	return service.Meta{
		Display:     "Lambda",
		Category:    "Compute",
		Description: "Serverless functions",
	}
}
