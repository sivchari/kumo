package acmpca

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"

	"github.com/sivchari/kumo/internal/service"
)

// targetPrefix is both the X-Amz-Target prefix of the JSON 1.1 protocol and
// the service name in the path of the Smithy RPC v2 CBOR protocol.
const targetPrefix = "ACMPrivateCA"

// Compile-time interface checks.
var (
	_ io.Closer                        = (*Service)(nil)
	_ service.JSONProtocolService      = (*Service)(nil)
	_ service.CBORProtocolService      = (*Service)(nil)
	_ interface{ Meta() service.Meta } = (*Service)(nil)
)

func init() {
	var opts []Option
	if dir := os.Getenv("KUMO_DATA_DIR"); dir != "" {
		opts = append(opts, WithDataDir(dir))
	}

	service.Register(New(NewMemoryStorage(opts...)))
}

// Service implements the AWS Private CA service.
type Service struct {
	storage  Storage
	handlers map[string]http.HandlerFunc
}

// New creates a new AWS Private CA service.
func New(storage Storage) *Service {
	s := &Service{storage: storage}
	s.handlers = s.operations()

	return s
}

// Name returns the service name.
func (s *Service) Name() string {
	return "acmpca"
}

// RegisterRoutes registers the AWS Private CA routes.
// AWS Private CA is reached through the JSON and CBOR protocol dispatchers,
// so no direct routes are registered here.
func (s *Service) RegisterRoutes(_ service.Router) {}

// TargetPrefix returns the X-Amz-Target header prefix for AWS Private CA.
func (s *Service) TargetPrefix() string {
	return targetPrefix
}

// JSONProtocol marks AWS Private CA as an AWS JSON 1.1 service.
func (s *Service) JSONProtocol() {}

// ServiceName returns the Smithy service name of the RPC v2 CBOR protocol.
func (s *Service) ServiceName() string {
	return targetPrefix
}

// CBORProtocol marks AWS Private CA as a Smithy RPC v2 CBOR service, which
// recent SDKs use in preference to JSON 1.1.
func (s *Service) CBORProtocol() {}

// DispatchAction routes a JSON 1.1 request by its X-Amz-Target header.
func (s *Service) DispatchAction(w http.ResponseWriter, r *http.Request) {
	_, operation, ok := strings.Cut(r.Header.Get("X-Amz-Target"), ".")
	if !ok {
		writeError(w, protocolJSON, errSerialization, "Missing or invalid X-Amz-Target header", http.StatusBadRequest)

		return
	}

	s.dispatch(w, r, operation)
}

// DispatchCBORAction routes an RPC v2 CBOR request by the operation in its path.
func (s *Service) DispatchCBORAction(w http.ResponseWriter, r *http.Request, operation string) {
	s.dispatch(w, r, operation)
}

// dispatch runs the handler of an operation.
func (s *Service) dispatch(w http.ResponseWriter, r *http.Request, operation string) {
	handler, ok := s.handlers[operation]
	if !ok {
		writeError(w, protocolOf(r), errUnknownOperation, fmt.Sprintf("Operation %s is not supported", operation), http.StatusBadRequest)

		return
	}

	handler(w, r)
}

// Storage returns the storage of the service, for the services that issue
// certificates from its CAs.
func (s *Service) Storage() Storage {
	return s.storage
}

// SetObjectStore gives audit reports the object store they are written to.
func (s *Service) SetObjectStore(objects ObjectStore) {
	if storage, ok := s.storage.(interface{ SetObjectStore(ObjectStore) }); ok {
		storage.SetObjectStore(objects)
	}
}

// Close saves the storage state if persistence is enabled.
func (s *Service) Close() error {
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
		Display:     "ACM PCA",
		Category:    "Security & Identity",
		Description: "Private certificate authority",
	}
}
