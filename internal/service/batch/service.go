package batch

import (
	"fmt"
	"io"
	"os"

	"github.com/sivchari/kumo/internal/service"
)

// Compile-time check that Service implements io.Closer.
var _ io.Closer = (*Service)(nil)

func init() {
	var opts []Option
	if dir := os.Getenv("KUMO_DATA_DIR"); dir != "" {
		opts = append(opts, WithDataDir(dir))
	}

	service.Register(New(NewMemoryStorage(opts...)))
}

// Service implements the Batch service.
type Service struct {
	storage Storage
}

// New creates a new Batch service.
func New(storage Storage) *Service {
	return &Service{
		storage: storage,
	}
}

// Name returns the service name.
func (s *Service) Name() string {
	return serviceName
}

// SigningName returns the SigV4 credential scope service name for Batch.
func (s *Service) SigningName() string {
	return serviceName
}

// RegisterRoutes registers the AWS-faithful Batch routes.
// Batch uses REST JSON protocol with paths like /v1/createcomputeenvironment.
func (s *Service) RegisterRoutes(r service.Router) {
	// Compute Environment operations
	r.Handle("POST", "/v1/createcomputeenvironment", s.CreateComputeEnvironment)
	r.Handle("POST", "/v1/updatecomputeenvironment", s.UpdateComputeEnvironment)
	r.Handle("POST", "/v1/deletecomputeenvironment", s.DeleteComputeEnvironment)
	r.Handle("POST", "/v1/describecomputeenvironments", s.DescribeComputeEnvironments)

	// Job Queue operations
	r.Handle("POST", "/v1/createjobqueue", s.CreateJobQueue)
	r.Handle("POST", "/v1/updatejobqueue", s.UpdateJobQueue)
	r.Handle("POST", "/v1/deletejobqueue", s.DeleteJobQueue)
	r.Handle("POST", "/v1/describejobqueues", s.DescribeJobQueues)

	// Job Definition operations
	r.Handle("POST", "/v1/registerjobdefinition", s.RegisterJobDefinition)
	r.Handle("POST", "/v1/deregisterjobdefinition", s.DeregisterJobDefinition)
	r.Handle("POST", "/v1/describejobdefinitions", s.DescribeJobDefinitions)

	// Job operations
	r.Handle("POST", "/v1/submitjob", s.SubmitJob)
	r.Handle("POST", "/v1/describejobs", s.DescribeJobs)
	r.Handle("POST", "/v1/terminatejob", s.TerminateJob)

	// Scheduling Policy operations
	r.Handle("POST", "/v1/createschedulingpolicy", s.CreateSchedulingPolicy)
	r.Handle("POST", "/v1/updateschedulingpolicy", s.UpdateSchedulingPolicy)
	r.Handle("POST", "/v1/deleteschedulingpolicy", s.DeleteSchedulingPolicy)
	r.Handle("POST", "/v1/describeschedulingpolicies", s.DescribeSchedulingPolicies)
	r.Handle("POST", "/v1/listschedulingpolicies", s.ListSchedulingPolicies)

	// Tag operations
	r.Handle("POST", "/v1/tags/{resourceArn}", s.TagResource)
	r.Handle("DELETE", "/v1/tags/{resourceArn}", s.UntagResource)
	r.Handle("GET", "/v1/tags/{resourceArn}", s.ListTagsForResource)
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
		Display:     "Batch",
		Category:    "Compute",
		Description: "Batch computing",
	}
}
