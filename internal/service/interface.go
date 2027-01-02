// Package service provides interfaces and utilities for AWS service implementations.
package service

import (
	"context"
	"crypto/rsa"
	"net/http"
	"net/url"
)

// Service is the common interface for all AWS service implementations.
type Service interface {
	// Name returns the service name (e.g., "s3", "sqs", "dynamodb").
	Name() string

	// RegisterRoutes registers the service's routes with the router.
	RegisterRoutes(r Router)
}

// Meta describes a service for documentation generation (e.g. the README
// service catalog). It carries the human-facing presentation of a service,
// distinct from the protocol-level identifiers used for routing.
type Meta struct {
	// Display is the human-readable service name, e.g. "DynamoDB Streams".
	Display string
	// Category is the catalog section the service belongs to, e.g. "Storage".
	Category string
	// Description is a one-line summary shown next to the service.
	Description string
}

// Describer is an optional interface for services that expose documentation
// metadata. The README generator (cmd/readme-gen) and its verifying test
// (internal/catalog) require every registered service to implement it.
type Describer interface {
	// Meta returns the service's documentation metadata.
	Meta() Meta
}

// SigV4Service is an optional interface for REST services routed by the
// SigV4 credential scope signing name instead of a kumo path prefix.
//
// Real AWS tells REST services apart by hostname, so on a single endpoint
// several services share identical paths (e.g. GET /tags/{resourceArn});
// the signing name in the credential scope is what still identifies the
// service. RegisterRoutes of a SigV4 service receives the scoped router
// for its signing name: the routes it registers are AWS-faithful paths
// reached by requests signed for that service. Patterns under kumo-native
// namespaces (/kumo, /_runtime) are path-routed instead, since their clients
// never sign. Unsigned requests to AWS paths are not served, matching AWS.
type SigV4Service interface {
	// SigningName returns the service name used in the SigV4 credential
	// scope, e.g. "ses" for SES v2.
	SigningName() string
}

// Starter is an optional interface for services with background work that needs
// the server to be listening, such as work that calls back into kumo.
type Starter interface {
	// Start begins the background work.
	Start()
	// Stop cuts the work short without waiting for it. The server calls it
	// before it stops accepting requests; the service's Close waits.
	Stop()
}

// Drainer is an optional interface for services with background work that
// writes to other services. The server drains them once it has stopped accepting
// requests and before it closes any service, so that what they write is saved.
type Drainer interface {
	// Drain waits for that work to end. It returns an error if some is still
	// running when ctx ends, having made sure that none of it is recorded as
	// done.
	Drain(ctx context.Context) error
}

// StagedDrainer is a Drainer with a place of its own in the order the server
// drains in. A Drainer without one is drained at DrainSenders.
type StagedDrainer interface {
	Drainer
	// DrainStage returns when the service is drained.
	DrainStage() DrainStage
}

// DrainStage orders the drains, so that what one service still sends does not
// reach another whose drain has ended.
type DrainStage int

// The stages of a drain. The first three follow one another.
const (
	// DrainSenders is for services that send to those of the later stages.
	DrainSenders DrainStage = iota
	// DrainRouters is for services that pass on what senders send them.
	DrainRouters
	// DrainReceivers is for services that senders and routers send to.
	DrainReceivers
	// DrainApart is for services that neither send to nor hear from the others,
	// which are drained alongside all the stages.
	DrainApart
)

// Router is the interface for registering HTTP routes.
type Router interface {
	// Handle registers a handler for the given method and pattern.
	Handle(method, pattern string, handler http.HandlerFunc)

	// HandleFunc is an alias for Handle for compatibility.
	HandleFunc(method, pattern string, handler http.HandlerFunc)
}

// Handler is the interface for operation handlers.
type Handler interface {
	// ServeHTTP handles the HTTP request.
	ServeHTTP(w http.ResponseWriter, r *http.Request)
}

// ExecuteAPIHandler is an optional interface for services that expose a
// deployed API invoke surface (execute-api). The router dispatches
// virtual-hosted execute-api requests ({apiId}.execute-api.<host>) to it.
type ExecuteAPIHandler interface {
	// HandleExecuteAPI handles an invocation for apiID. invokePath is the
	// request path after the host, e.g. "/dev/items" (including the stage
	// segment). It returns false when apiID is not managed by this service,
	// so the router can try another handler.
	HandleExecuteAPI(w http.ResponseWriter, r *http.Request, apiID, invokePath string) bool
}

// FunctionURLHandler is an optional interface for services that serve Lambda
// function URLs. The router dispatches virtual-hosted function URL requests
// ({urlId}.lambda-url.<host>) to it.
type FunctionURLHandler interface {
	// HandleFunctionURL handles an invocation of the function URL urlID. It
	// returns false when no function URL with that id exists, so the router
	// can answer the way AWS does for an unknown URL.
	HandleFunctionURL(w http.ResponseWriter, r *http.Request, urlID string) bool
}

// TokenKeyProvider is an optional interface for services that sign tokens, so
// that a service verifying them takes the key without an HTTP request.
type TokenKeyProvider interface {
	// TokenKey returns the public key that verifies the tokens of a user pool
	// and its key id, and false when the service has no such pool.
	TokenKey(ctx context.Context, userPoolID string) (key *rsa.PublicKey, keyID string, ok bool)
}

// LinkActionService is an optional interface for services that put a link to
// one of their actions into a message, such as the SNS SubscribeURL. The link
// is opened with an anonymous GET on "/?Action=<name>&...", which the router
// hands to HandleLinkAction before it considers any other route.
type LinkActionService interface {
	// LinkActions returns the Action values reachable through such a link.
	LinkActions() []string

	// HandleLinkAction serves the link; the action and its parameters are in
	// the query string of r.
	HandleLinkAction(w http.ResponseWriter, r *http.Request)
}

// JSONProtocolService is an optional interface for services using AWS JSON 1.0 protocol.
// Services implementing this interface will have their handlers dispatched via
// a unified POST / endpoint based on the X-Amz-Target header.
type JSONProtocolService interface {
	// TargetPrefix returns the X-Amz-Target prefix for this service.
	// e.g., "AmazonSQS" for SQS, "DynamoDB_20120810" for DynamoDB
	TargetPrefix() string

	// DispatchAction handles the JSON protocol request after routing.
	DispatchAction(w http.ResponseWriter, r *http.Request)

	// JSONProtocol is a marker method to distinguish from QueryProtocolService.
	JSONProtocol()
}

// QueryProtocolService is an optional interface for services using AWS Query protocol.
// Services implementing this interface will have their handlers dispatched via
// a unified POST / endpoint, with form data converted to JSON before dispatch.
type QueryProtocolService interface {
	// TargetPrefix returns the target prefix for this service.
	// This is used to set the X-Amz-Target header after converting
	// the Query request to JSON format.
	// e.g., "AmazonSimpleNotificationService" for SNS
	TargetPrefix() string

	// DispatchAction handles the request after Query-to-JSON conversion.
	DispatchAction(w http.ResponseWriter, r *http.Request)

	// Actions returns the list of action names this service handles.
	// This is used by the dispatcher to route requests to the correct service.
	Actions() []string

	// ServiceIdentifier returns the SDK service identifier sent in the User-Agent header.
	// e.g., "rds", "neptune", "ec2"
	// This is used to disambiguate actions shared by multiple Query protocol services.
	ServiceIdentifier() string

	// QueryProtocol is a marker method to distinguish from JSONProtocolService.
	QueryProtocol()
}

// QueryResourceOwner is an optional interface for Query protocol services that
// sign with the same name and share actions, as RDS, Neptune and DocumentDB do.
// It lets the dispatcher route a request that names none of them, or a call on
// the tags of a resource held by another of them, to the one it concerns.
type QueryResourceOwner interface {
	// HoldsQueryResource reports whether the parameters of a request name a
	// resource the service holds.
	HoldsQueryResource(ctx context.Context, params url.Values) bool

	// HoldsQueryResourceAsSpelled reports whether such a resource is held under
	// the identifier exactly as the parameters spell it. Identifiers match in
	// any case, so this tells apart resources that several services hold.
	HoldsQueryResourceAsSpelled(ctx context.Context, params url.Values) bool

	// OwnsEngine reports whether a request to create a resource of the database
	// engine is for this service rather than for the one the signing name is
	// called after, which takes every engine no other service owns.
	OwnsEngine(engine string) bool
}

// CBORProtocolService is an optional interface for services using Smithy RPC v2 CBOR protocol.
// Services implementing this interface will have their handlers dispatched via
// URL-based routing: /service/{serviceName}/operation/{operationName}.
type CBORProtocolService interface {
	// ServiceName returns the Smithy service name used in the URL path.
	// e.g., "GraniteServiceVersion20100801" for CloudWatch
	ServiceName() string

	// DispatchCBORAction handles the RPC v2 CBOR protocol request.
	// The operation name is extracted from the URL path.
	DispatchCBORAction(w http.ResponseWriter, r *http.Request, operation string)

	// CBORProtocol is a marker method for CBOR protocol services.
	CBORProtocol()
}
