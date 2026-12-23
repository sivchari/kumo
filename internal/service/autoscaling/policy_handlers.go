package autoscaling

import (
	"context"
	"fmt"
)

const (
	defaultPoliciesPageSize = 50
	maxPoliciesPageSize     = 100
)

type putScalingPolicyResult struct {
	PolicyARN string `xml:"PolicyARN"`
}

type describePoliciesResult struct {
	ScalingPolicies []*ScalingPolicy `xml:"ScalingPolicies>member"`
	NextToken       string           `xml:"NextToken,omitempty"`
}

func (s *Service) policyOperations() map[string]operation {
	return map[string]operation{
		"DeletePolicy":     handle(s.deletePolicy),
		"DescribePolicies": handle(s.describePolicies),
		"ExecutePolicy":    handle(s.executePolicy),
		"PutScalingPolicy": handle(s.putScalingPolicy),
	}
}

func (s *Service) putScalingPolicy(ctx context.Context, req *PutScalingPolicyRequest) (any, error) {
	if req.PredictiveScalingConfiguration != nil {
		return nil, validationError("Predictive scaling policies are not supported: kumo has no metrics to forecast from")
	}

	arn, err := s.storage.PutScalingPolicy(ctx, &req.ScalingPolicy)
	if err != nil {
		return nil, fmt.Errorf("failed to put the policy: %w", err)
	}

	return &putScalingPolicyResult{PolicyARN: arn}, nil
}

func (s *Service) describePolicies(ctx context.Context, req *DescribePoliciesRequest) (any, error) {
	all, err := s.storage.DescribePolicies(ctx, req)
	if err != nil {
		return nil, fmt.Errorf("failed to list policies: %w", err)
	}

	page, next, err := paginate(all, req.Page, defaultPoliciesPageSize, maxPoliciesPageSize)
	if err != nil {
		return nil, err
	}

	return &describePoliciesResult{ScalingPolicies: page, NextToken: next}, nil
}

func (s *Service) deletePolicy(ctx context.Context, req *PolicyRequest) (any, error) {
	if err := s.storage.DeletePolicy(ctx, req.AutoScalingGroupName, req.PolicyName); err != nil {
		return nil, fmt.Errorf("failed to delete the policy: %w", err)
	}

	return noResult{}, nil
}

func (s *Service) executePolicy(ctx context.Context, req *ExecutePolicyRequest) (any, error) {
	if err := s.storage.ExecutePolicy(ctx, req); err != nil {
		return nil, fmt.Errorf("failed to execute the policy: %w", err)
	}

	// A policy named by ARN alone does not say which group changed.
	if req.AutoScalingGroupName == "" {
		s.reconcileAll(ctx)
	} else {
		s.reconcile(ctx, req.AutoScalingGroupName)
	}

	return noResult{}, nil
}
