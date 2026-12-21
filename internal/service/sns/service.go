package sns

import (
	"fmt"
	"io"
	"os"

	"github.com/sivchari/kumo/internal/service"
)

// serviceName is the name of the service in ARNs and in the registry.
const serviceName = "sns"

// Compile-time check that Service implements io.Closer.
var _ io.Closer = (*Service)(nil)

func init() {
	var opts []Option
	if dir := os.Getenv("KUMO_DATA_DIR"); dir != "" {
		opts = append(opts, WithDataDir(dir))
	}

	storage := NewMemoryStorage("", opts...)
	service.Register(New(storage))
}

// Service implements the SNS service.
type Service struct {
	storage Storage
}

// New creates a new SNS service.
func New(storage Storage) *Service {
	return &Service{
		storage: storage,
	}
}

// Name returns the service name.
func (s *Service) Name() string {
	return serviceName
}

// RegisterRoutes registers routes with the router.
// SNS uses Query protocol, so routes are registered via DispatchAction.
func (s *Service) RegisterRoutes(_ service.Router) {
	// SNS uses Query protocol, routing is handled by DispatchAction.
}

// TargetPrefix returns the X-Amz-Target header prefix for SNS.
func (s *Service) TargetPrefix() string {
	return "AmazonSimpleNotificationService"
}

// Actions returns the list of action names this service handles.
func (s *Service) Actions() []string {
	return []string{
		"CreateTopic",
		"DeleteTopic",
		"ListTopics",
		"Subscribe",
		"Unsubscribe",
		"Publish",
		"PublishBatch",
		actionConfirmSubscription,
		"ListSubscriptions",
		"ListSubscriptionsByTopic",
		"GetSubscriptionAttributes",
		"SetSubscriptionAttributes",
		"GetTopicAttributes",
		"SetTopicAttributes",
		"ListTagsForResource",
		"TagResource",
		"UntagResource",
		"CheckIfPhoneNumberIsOptedOut",
		"ListPhoneNumbersOptedOut",
		"OptInPhoneNumber",
		"CreatePlatformApplication",
		"DeletePlatformApplication",
		"GetPlatformApplicationAttributes",
		"SetPlatformApplicationAttributes",
		"ListPlatformApplications",
		"CreatePlatformEndpoint",
		"DeleteEndpoint",
		"GetEndpointAttributes",
		"SetEndpointAttributes",
		"ListEndpointsByPlatformApplication",
	}
}

// ServiceIdentifier returns the SDK service identifier for User-Agent disambiguation.
func (s *Service) ServiceIdentifier() string {
	return serviceName
}

// QueryProtocol is a marker method that indicates SNS uses AWS Query protocol.
func (s *Service) QueryProtocol() {}

// Storage returns the SNS storage.
// This can be used to set up cross-service integration (e.g., SNS to SQS).
func (s *Service) Storage() Storage {
	return s.storage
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
		Display:     "SNS",
		Category:    "Messaging & Integration",
		Description: "Pub/Sub messaging",
	}
}
