package autoscaling

import (
	"context"
	"errors"
	"fmt"
)

const (
	defaultScheduledPageSize = 50
	maxScheduledPageSize     = 100
	maxBatchScheduledActions = 50
)

// failedScheduledAction is the failure of one action of a batch.
type failedScheduledAction struct {
	ScheduledActionName string `xml:"ScheduledActionName"`
	ErrorCode           string `xml:"ErrorCode"`
	ErrorMessage        string `xml:"ErrorMessage"`
}

type batchPutResult struct {
	Failed []failedScheduledAction `xml:"FailedScheduledUpdateGroupActions>member"`
}

type batchDeleteResult struct {
	Failed []failedScheduledAction `xml:"FailedScheduledActions>member"`
}

type describeScheduledActionsResult struct {
	ScheduledUpdateGroupActions []*ScheduledAction `xml:"ScheduledUpdateGroupActions>member"`
	NextToken                   string             `xml:"NextToken,omitempty"`
}

func (s *Service) scheduleOperations() map[string]operation {
	return map[string]operation{
		"BatchDeleteScheduledAction":         handle(s.batchDeleteScheduledAction),
		"BatchPutScheduledUpdateGroupAction": handle(s.batchPutScheduledAction),
		"DeleteScheduledAction":              handle(s.deleteScheduledAction),
		"DescribeScheduledActions":           handle(s.describeScheduledActions),
		"PutScheduledUpdateGroupAction":      handle(s.putScheduledAction),
	}
}

func (s *Service) putScheduledAction(ctx context.Context, req *PutScheduledActionRequest) (any, error) {
	if err := requireNames(groupName(req.AutoScalingGroupName)); err != nil {
		return nil, err
	}

	if err := s.storage.PutScheduledAction(ctx, req.AutoScalingGroupName, &req.ScheduledAction); err != nil {
		return nil, fmt.Errorf("failed to put the scheduled action: %w", err)
	}

	return noResult{}, nil
}

// batch runs one call per name and collects the failures. A missing group
// fails the whole request.
func (s *Service) batch(ctx context.Context, group string, names []string, call func(i int) error) ([]failedScheduledAction, error) {
	if err := requireNames(groupName(group)); err != nil {
		return nil, err
	}

	if len(names) == 0 || len(names) > maxBatchScheduledActions {
		return nil, validationError("A batch holds 1 to %d scheduled actions", maxBatchScheduledActions)
	}

	if _, err := s.storage.Group(ctx, group); err != nil {
		return nil, fmt.Errorf("failed to read the group: %w", err)
	}

	failed := []failedScheduledAction{}

	for i, name := range names {
		err := call(i)
		if err == nil {
			continue
		}

		var apiErr *Error
		if !errors.As(err, &apiErr) {
			return nil, err
		}

		failed = append(failed, failedScheduledAction{ScheduledActionName: name, ErrorCode: apiErr.Code, ErrorMessage: apiErr.Message})
	}

	return failed, nil
}

func (s *Service) batchPutScheduledAction(ctx context.Context, req *BatchPutScheduledActionRequest) (any, error) {
	actions := req.ScheduledUpdateGroupActions

	names := make([]string, len(actions))
	for i := range actions {
		names[i] = actions[i].ScheduledActionName
	}

	failed, err := s.batch(ctx, req.AutoScalingGroupName, names, func(i int) error {
		return s.storage.PutScheduledAction(ctx, req.AutoScalingGroupName, &actions[i])
	})
	if err != nil {
		return nil, err
	}

	return &batchPutResult{Failed: failed}, nil
}

func (s *Service) deleteScheduledAction(ctx context.Context, req *ScheduledActionRequest) (any, error) {
	if err := requireNames(groupName(req.AutoScalingGroupName), [2]string{"ScheduledActionName", req.ScheduledActionName}); err != nil {
		return nil, err
	}

	if err := s.storage.DeleteScheduledAction(ctx, req.AutoScalingGroupName, req.ScheduledActionName); err != nil {
		return nil, fmt.Errorf("failed to delete the scheduled action: %w", err)
	}

	return noResult{}, nil
}

func (s *Service) batchDeleteScheduledAction(ctx context.Context, req *BatchDeleteScheduledActionRequest) (any, error) {
	failed, err := s.batch(ctx, req.AutoScalingGroupName, req.ScheduledActionNames, func(i int) error {
		return s.storage.DeleteScheduledAction(ctx, req.AutoScalingGroupName, req.ScheduledActionNames[i])
	})
	if err != nil {
		return nil, err
	}

	return &batchDeleteResult{Failed: failed}, nil
}

func (s *Service) describeScheduledActions(ctx context.Context, req *DescribeScheduledActionsRequest) (any, error) {
	// An action that has run for the last time is no longer listed.
	if req.AutoScalingGroupName == "" {
		s.reconcileAll(ctx)
	} else {
		s.reconcile(ctx, req.AutoScalingGroupName)
	}

	all, err := s.storage.DescribeScheduledActions(ctx, req)
	if err != nil {
		return nil, fmt.Errorf("failed to list scheduled actions: %w", err)
	}

	page, next, err := paginate(all, req.Page, defaultScheduledPageSize, maxScheduledPageSize)
	if err != nil {
		return nil, err
	}

	return &describeScheduledActionsResult{ScheduledUpdateGroupActions: page, NextToken: next}, nil
}
