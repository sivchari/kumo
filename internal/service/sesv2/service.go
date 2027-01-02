package sesv2

import (
	"fmt"
	"io"
	"os"

	"github.com/sivchari/kumo/internal/service"
)

// Compile-time check that Service implements io.Closer.
var _ io.Closer = (*Service)(nil)

var shared *MemoryStorage

func init() {
	var opts []Option
	if dir := os.Getenv("KUMO_DATA_DIR"); dir != "" {
		opts = append(opts, WithDataDir(dir))
	}

	shared = NewMemoryStorage(opts...)
	service.Register(New(shared))
}

// Shared returns the store of the registered service, which SES v1 uses as
// well: both APIs act on one account.
func Shared() *MemoryStorage {
	return shared
}

// Service implements the SES v2 service.
type Service struct {
	storage Storage
}

// New creates a new SES v2 service.
func New(storage Storage) *Service {
	return &Service{
		storage: storage,
	}
}

// Name returns the service name.
func (s *Service) Name() string {
	return "sesv2"
}

// Storage returns the storage, which the server connects to the services that
// event destinations name.
func (s *Service) Storage() Storage {
	return s.storage
}

// SigningName returns the SigV4 credential scope service name for SES.
func (s *Service) SigningName() string {
	return "ses"
}

// RegisterRoutes registers the AWS-faithful SES v2 routes and the
// kumo-specific test endpoint.
func (s *Service) RegisterRoutes(r service.Router) {
	r.HandleFunc("GET", "/kumo/ses/v2/sent-emails", s.GetSentEmails)

	s.registerIdentityRoutes(r)
	s.registerConfigurationSetRoutes(r)
	s.registerAccountRoutes(r)
	s.registerMessageRoutes(r)

	for _, method := range []string{"GET", "POST", "PUT", "PATCH", "DELETE"} {
		r.HandleFunc(method, "/v2/email/{path...}", unknownOperation)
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
		Display:     "SES v2",
		Category:    "Application Integration",
		Description: "Email service (v2 API)",
	}
}
