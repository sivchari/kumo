package batch

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"

	"github.com/sivchari/kumo/internal/service"
)

// input is a pointer to the request of an operation that can check itself.
type input[T any] interface {
	*T
	validate() error
}

// serve decodes and checks the request of an operation, runs it and writes what it returns.
func serve[T any, P input[T]](w http.ResponseWriter, r *http.Request, run func(context.Context, P) (any, error)) {
	req := P(new(T))
	if err := service.ReadJSONRequest(r, req); err != nil {
		writeError(w, errClient, "Invalid request body", http.StatusBadRequest)

		return
	}

	if err := req.validate(); err != nil {
		handleStorageError(w, err)

		return
	}

	out, err := run(r.Context(), req)
	if err != nil {
		handleStorageError(w, err)

		return
	}

	writeJSONResponse(w, out)
}

// CreateComputeEnvironment handles the CreateComputeEnvironment operation.
func (s *Service) CreateComputeEnvironment(w http.ResponseWriter, r *http.Request) {
	serve(w, r, func(ctx context.Context, req *CreateComputeEnvironmentInput) (any, error) {
		ce, err := s.storage.CreateComputeEnvironment(ctx, req)
		if err != nil {
			return nil, fmt.Errorf("create-compute-environment failed: %w", err)
		}

		return CreateComputeEnvironmentOutput{
			ComputeEnvironmentARN:  ce.ComputeEnvironmentARN,
			ComputeEnvironmentName: ce.ComputeEnvironmentName,
		}, nil
	})
}

// UpdateComputeEnvironment handles the UpdateComputeEnvironment operation.
func (s *Service) UpdateComputeEnvironment(w http.ResponseWriter, r *http.Request) {
	serve(w, r, func(ctx context.Context, req *UpdateComputeEnvironmentInput) (any, error) {
		ce, err := s.storage.UpdateComputeEnvironment(ctx, req)
		if err != nil {
			return nil, fmt.Errorf("update-compute-environment failed: %w", err)
		}

		return CreateComputeEnvironmentOutput{
			ComputeEnvironmentARN:  ce.ComputeEnvironmentARN,
			ComputeEnvironmentName: ce.ComputeEnvironmentName,
		}, nil
	})
}

// DeleteComputeEnvironment handles the DeleteComputeEnvironment operation.
func (s *Service) DeleteComputeEnvironment(w http.ResponseWriter, r *http.Request) {
	serve(w, r, func(ctx context.Context, req *DeleteComputeEnvironmentInput) (any, error) {
		if err := s.storage.DeleteComputeEnvironment(ctx, req.ComputeEnvironment); err != nil {
			return nil, fmt.Errorf("delete-compute-environment failed: %w", err)
		}

		return struct{}{}, nil
	})
}

// DescribeComputeEnvironments handles the DescribeComputeEnvironments operation.
func (s *Service) DescribeComputeEnvironments(w http.ResponseWriter, r *http.Request) {
	serve(w, r, func(ctx context.Context, req *DescribeComputeEnvironmentsInput) (any, error) {
		ces, err := s.storage.DescribeComputeEnvironments(ctx, req.ComputeEnvironments)
		if err != nil {
			return nil, fmt.Errorf("describe-compute-environments failed: %w", err)
		}

		ces, next, err := pageOf(ces, func(ce ComputeEnvironment) string { return ce.ComputeEnvironmentName },
			listScope("compute-environments", resourceNames(kindComputeEnvironment, req.ComputeEnvironments)),
			req.MaxResults, req.NextToken)
		if err != nil {
			return nil, err
		}

		return DescribeComputeEnvironmentsOutput{ComputeEnvironments: ces, NextToken: next}, nil
	})
}

// CreateJobQueue handles the CreateJobQueue operation.
func (s *Service) CreateJobQueue(w http.ResponseWriter, r *http.Request) {
	serve(w, r, func(ctx context.Context, req *CreateJobQueueInput) (any, error) {
		jq, err := s.storage.CreateJobQueue(ctx, req)
		if err != nil {
			return nil, fmt.Errorf("create-job-queue failed: %w", err)
		}

		return CreateJobQueueOutput{JobQueueARN: jq.JobQueueARN, JobQueueName: jq.JobQueueName}, nil
	})
}

// UpdateJobQueue handles the UpdateJobQueue operation.
func (s *Service) UpdateJobQueue(w http.ResponseWriter, r *http.Request) {
	serve(w, r, func(ctx context.Context, req *UpdateJobQueueInput) (any, error) {
		jq, err := s.storage.UpdateJobQueue(ctx, req)
		if err != nil {
			return nil, fmt.Errorf("update-job-queue failed: %w", err)
		}

		return CreateJobQueueOutput{JobQueueARN: jq.JobQueueARN, JobQueueName: jq.JobQueueName}, nil
	})
}

// DeleteJobQueue handles the DeleteJobQueue operation.
func (s *Service) DeleteJobQueue(w http.ResponseWriter, r *http.Request) {
	serve(w, r, func(ctx context.Context, req *DeleteJobQueueInput) (any, error) {
		if err := s.storage.DeleteJobQueue(ctx, req.JobQueue); err != nil {
			return nil, fmt.Errorf("delete-job-queue failed: %w", err)
		}

		return struct{}{}, nil
	})
}

// DescribeJobQueues handles the DescribeJobQueues operation.
func (s *Service) DescribeJobQueues(w http.ResponseWriter, r *http.Request) {
	serve(w, r, func(ctx context.Context, req *DescribeJobQueuesInput) (any, error) {
		jqs, err := s.storage.DescribeJobQueues(ctx, req.JobQueues)
		if err != nil {
			return nil, fmt.Errorf("describe-job-queues failed: %w", err)
		}

		jqs, next, err := pageOf(jqs, func(jq JobQueue) string { return jq.JobQueueName },
			listScope("job-queues", resourceNames(kindJobQueue, req.JobQueues)), req.MaxResults, req.NextToken)
		if err != nil {
			return nil, err
		}

		return DescribeJobQueuesOutput{JobQueues: jqs, NextToken: next}, nil
	})
}

// RegisterJobDefinition handles the RegisterJobDefinition operation.
func (s *Service) RegisterJobDefinition(w http.ResponseWriter, r *http.Request) {
	serve(w, r, func(ctx context.Context, req *RegisterJobDefinitionInput) (any, error) {
		jd, err := s.storage.RegisterJobDefinition(ctx, req)
		if err != nil {
			return nil, fmt.Errorf("register-job-definition failed: %w", err)
		}

		return RegisterJobDefinitionOutput{
			JobDefinitionARN:  jd.JobDefinitionARN,
			JobDefinitionName: jd.JobDefinitionName,
			Revision:          jd.Revision,
		}, nil
	})
}

// DeregisterJobDefinition handles the DeregisterJobDefinition operation.
func (s *Service) DeregisterJobDefinition(w http.ResponseWriter, r *http.Request) {
	serve(w, r, func(ctx context.Context, req *DeregisterJobDefinitionInput) (any, error) {
		if err := s.storage.DeregisterJobDefinition(ctx, req.JobDefinition); err != nil {
			return nil, fmt.Errorf("deregister-job-definition failed: %w", err)
		}

		return struct{}{}, nil
	})
}

// DescribeJobDefinitions handles the DescribeJobDefinitions operation.
func (s *Service) DescribeJobDefinitions(w http.ResponseWriter, r *http.Request) {
	serve(w, r, func(ctx context.Context, req *DescribeJobDefinitionsInput) (any, error) {
		jds, err := s.storage.DescribeJobDefinitions(ctx, req.JobDefinitions, req.JobDefinitionName, req.Status)
		if err != nil {
			return nil, fmt.Errorf("describe-job-definitions failed: %w", err)
		}

		scope := listScope("job-definitions "+req.JobDefinitionName+" "+req.Status,
			resourceNames(kindJobDefinition, req.JobDefinitions))
		// By name, then the latest revision first.
		order := func(jd JobDefinition) string {
			return fmt.Sprintf("%s\x00%010d", jd.JobDefinitionName, math.MaxInt32-jd.Revision)
		}

		jds, next, err := pageOf(jds, order, scope, req.MaxResults, req.NextToken)
		if err != nil {
			return nil, err
		}

		return DescribeJobDefinitionsOutput{JobDefinitions: jds, NextToken: next}, nil
	})
}

// SubmitJob handles the SubmitJob operation.
func (s *Service) SubmitJob(w http.ResponseWriter, r *http.Request) {
	serve(w, r, func(ctx context.Context, req *SubmitJobInput) (any, error) {
		job, err := s.storage.SubmitJob(ctx, req)
		if err != nil {
			return nil, fmt.Errorf("submit-job failed: %w", err)
		}

		return SubmitJobOutput{JobARN: job.JobARN, JobID: job.JobID, JobName: job.JobName}, nil
	})
}

// DescribeJobs handles the DescribeJobs operation.
func (s *Service) DescribeJobs(w http.ResponseWriter, r *http.Request) {
	serve(w, r, func(ctx context.Context, req *DescribeJobsInput) (any, error) {
		jobs, err := s.storage.DescribeJobs(ctx, req.Jobs)
		if err != nil {
			return nil, fmt.Errorf("describe-jobs failed: %w", err)
		}

		return DescribeJobsOutput{Jobs: jobs}, nil
	})
}

// TerminateJob handles the TerminateJob operation.
func (s *Service) TerminateJob(w http.ResponseWriter, r *http.Request) {
	serve(w, r, func(ctx context.Context, req *TerminateJobInput) (any, error) {
		if err := s.storage.TerminateJob(ctx, req.JobID, req.Reason); err != nil {
			return nil, fmt.Errorf("terminate-job failed: %w", err)
		}

		return struct{}{}, nil
	})
}

// CreateSchedulingPolicy handles the CreateSchedulingPolicy operation.
func (s *Service) CreateSchedulingPolicy(w http.ResponseWriter, r *http.Request) {
	serve(w, r, func(ctx context.Context, req *CreateSchedulingPolicyInput) (any, error) {
		policy, err := s.storage.CreateSchedulingPolicy(ctx, req)
		if err != nil {
			return nil, fmt.Errorf("create-scheduling-policy failed: %w", err)
		}

		return CreateSchedulingPolicyOutput{ARN: policy.ARN, Name: policy.Name}, nil
	})
}

// UpdateSchedulingPolicy handles the UpdateSchedulingPolicy operation.
func (s *Service) UpdateSchedulingPolicy(w http.ResponseWriter, r *http.Request) {
	serve(w, r, func(ctx context.Context, req *UpdateSchedulingPolicyInput) (any, error) {
		if err := s.storage.UpdateSchedulingPolicy(ctx, req); err != nil {
			return nil, fmt.Errorf("update-scheduling-policy failed: %w", err)
		}

		return struct{}{}, nil
	})
}

// DeleteSchedulingPolicy handles the DeleteSchedulingPolicy operation.
func (s *Service) DeleteSchedulingPolicy(w http.ResponseWriter, r *http.Request) {
	serve(w, r, func(ctx context.Context, req *DeleteSchedulingPolicyInput) (any, error) {
		if err := s.storage.DeleteSchedulingPolicy(ctx, req.ARN); err != nil {
			return nil, fmt.Errorf("delete-scheduling-policy failed: %w", err)
		}

		return struct{}{}, nil
	})
}

// DescribeSchedulingPolicies handles the DescribeSchedulingPolicies operation.
func (s *Service) DescribeSchedulingPolicies(w http.ResponseWriter, r *http.Request) {
	serve(w, r, func(ctx context.Context, req *DescribeSchedulingPoliciesInput) (any, error) {
		policies, err := s.storage.DescribeSchedulingPolicies(ctx, req.ARNs)
		if err != nil {
			return nil, fmt.Errorf("describe-scheduling-policies failed: %w", err)
		}

		return DescribeSchedulingPoliciesOutput{SchedulingPolicies: policies}, nil
	})
}

// ListSchedulingPolicies handles the ListSchedulingPolicies operation.
func (s *Service) ListSchedulingPolicies(w http.ResponseWriter, r *http.Request) {
	serve(w, r, func(ctx context.Context, req *ListSchedulingPoliciesInput) (any, error) {
		policies, err := s.storage.ListSchedulingPolicies(ctx)
		if err != nil {
			return nil, fmt.Errorf("list-scheduling-policies failed: %w", err)
		}

		policies, next, err := pageOf(policies, func(p SchedulingPolicy) string { return p.Name },
			listScope("scheduling-policies", nil), req.MaxResults, req.NextToken)
		if err != nil {
			return nil, err
		}

		listing := make([]SchedulingPolicyListing, 0, len(policies))
		for _, p := range policies {
			listing = append(listing, SchedulingPolicyListing{ARN: p.ARN})
		}

		return ListSchedulingPoliciesOutput{SchedulingPolicies: listing, NextToken: next}, nil
	})
}

// TagResource handles the TagResource operation.
func (s *Service) TagResource(w http.ResponseWriter, r *http.Request) {
	serve(w, r, func(ctx context.Context, req *TagResourceInput) (any, error) {
		if err := s.storage.TagResource(ctx, r.PathValue("resourceArn"), req.Tags); err != nil {
			return nil, fmt.Errorf("tag-resource failed: %w", err)
		}

		return struct{}{}, nil
	})
}

// UntagResource handles the UntagResource operation.
func (s *Service) UntagResource(w http.ResponseWriter, r *http.Request) {
	keys := r.URL.Query()["tagKeys"]
	if len(keys) == 0 || len(keys) > maxTags {
		handleStorageError(w, refuse("tagKeys must have 1 to %d entries", maxTags))

		return
	}

	for _, key := range keys {
		if err := checkTagKey(key); err != nil {
			handleStorageError(w, err)

			return
		}
	}

	if err := s.storage.UntagResource(r.Context(), r.PathValue("resourceArn"), keys); err != nil {
		handleStorageError(w, err)

		return
	}

	writeJSONResponse(w, struct{}{})
}

// ListTagsForResource handles the ListTagsForResource operation.
func (s *Service) ListTagsForResource(w http.ResponseWriter, r *http.Request) {
	tags, err := s.storage.ListTagsForResource(r.Context(), r.PathValue("resourceArn"))
	if err != nil {
		handleStorageError(w, err)

		return
	}

	writeJSONResponse(w, ListTagsForResourceOutput{Tags: tags})
}

// writeJSONResponse writes a JSON response with HTTP 200 OK.
func writeJSONResponse(w http.ResponseWriter, v any) {
	service.WriteJSONResponse(w, service.ContentTypeAmzJSON11, v)
}

// writeError writes an error response.
func writeError(w http.ResponseWriter, code, message string, status int) {
	service.WriteJSONError(w, service.ContentTypeAmzJSON11, code, message, status)
}

// handleStorageError handles storage errors and writes appropriate response.
func handleStorageError(w http.ResponseWriter, err error) {
	var batchErr *Error
	if errors.As(err, &batchErr) {
		writeError(w, batchErr.Code, batchErr.Message, http.StatusBadRequest)

		return
	}

	writeError(w, "ServerException", "Internal server error", http.StatusInternalServerError)
}
