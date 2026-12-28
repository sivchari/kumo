package sqs

import (
	"context"
	"fmt"
	"time"
)

// AddPermission adds a cross-account permission statement to a queue's
// access policy.
func (s *MemoryStorage) AddPermission(_ context.Context, queueURL, label string, awsAccountIDs, actions []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	_, qd, err := s.resolveQueueData(queueURL)
	if err != nil {
		return err
	}

	if len(actions) == 0 {
		return &QueueError{Code: errCodeMissingParameter, Message: "The request must contain the parameter Actions."}
	}

	if len(actions) > policyMaxActionsPerStatement {
		return &QueueError{
			Code:    "OverLimit",
			Message: fmt.Sprintf("%d Actions were found, maximum allowed is %d.", len(actions), policyMaxActionsPerStatement),
		}
	}

	if len(awsAccountIDs) == 0 {
		return &QueueError{
			Code:    errCodeInvalidParameterValue,
			Message: "Value [] for parameter PrincipalId is invalid. Reason: Unable to verify.",
		}
	}

	for _, action := range actions {
		if _, ok := permissionActions[action]; !ok {
			return &QueueError{
				Code:    errCodeInvalidParameterValue,
				Message: fmt.Sprintf("Value SQS:%s for parameter ActionName is invalid. Reason: Only the queue owner is allowed to invoke this action.", action),
			}
		}
	}

	doc, err := parsePolicy(qd.Queue.Policy, qd.Queue.ARN)
	if err != nil {
		return err
	}

	if doc.hasStatement(label) {
		return &QueueError{
			Code:    errCodeInvalidParameterValue,
			Message: fmt.Sprintf("Value %s for parameter Label is invalid. Reason: Already exists.", label),
		}
	}

	doc.Statement = append(doc.Statement, buildPermissionStatement(label, qd.Queue.ARN, awsAccountIDs, actions))

	policy, err := doc.marshal()
	if err != nil {
		return err
	}

	qd.Queue.Policy = policy
	qd.Queue.LastModifiedTimestamp = time.Now()

	s.saveLocked()

	return nil
}

// RemovePermission removes the permission statement identified by label from
// a queue's access policy.
func (s *MemoryStorage) RemovePermission(_ context.Context, queueURL, label string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	_, qd, err := s.resolveQueueData(queueURL)
	if err != nil {
		return err
	}

	doc, err := parsePolicy(qd.Queue.Policy, qd.Queue.ARN)
	if err != nil {
		return err
	}

	if !doc.removeStatement(label) {
		return &QueueError{
			Code:    errCodeInvalidParameterValue,
			Message: fmt.Sprintf("Value %s for parameter Label is invalid. Reason: can't find label on existing policy.", label),
		}
	}

	policy, err := doc.marshal()
	if err != nil {
		return err
	}

	qd.Queue.Policy = policy
	qd.Queue.LastModifiedTimestamp = time.Now()

	s.saveLocked()

	return nil
}
