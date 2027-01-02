package elbv2

import (
	"errors"
	"fmt"
	"strconv"
	"sync"
	"testing"
)

// Requests arrive in parallel, as from a Terraform apply. The race detector
// fails the test if one of them reaches the maps without the lock.
func TestMemoryStorage_ParallelRequests(t *testing.T) {
	t.Parallel()

	const requests = 20

	ctx := t.Context()
	s := NewMemoryStorage()
	made := newCopyResources(t, s)

	// Each kind of change runs on its own: the lock of another kind would
	// order the calls and hide a missing one from the race detector.
	changes := []func(i int) error{
		func(i int) error {
			_, err := s.CreateTargetGroup(ctx, &CreateTargetGroupRequest{Name: fmt.Sprintf("tg-%d", i)})

			return err
		},
		func(i int) error {
			_, err := s.CreateRule(ctx, made.listener.ListenerArn, strconv.Itoa(100+i), nil, nil)

			return err
		},
		func(i int) error {
			return s.RegisterTargets(ctx, made.tg.TargetGroupArn, []Target{{ID: fmt.Sprintf("i-%d", i)}})
		},
	}

	for _, change := range changes {
		var wg sync.WaitGroup

		for i := range requests {
			wg.Go(func() {
				changeErr := change(i)
				_, describeErr := s.DescribeTargetGroups(ctx, nil, nil, "")

				if err := errors.Join(changeErr, describeErr); err != nil {
					t.Error(err)
				}
			})
		}

		wg.Wait()
	}

	health, healthErr := s.DescribeTargetHealth(ctx, made.tg.TargetGroupArn, nil)
	rules, ruleErr := s.DescribeRules(ctx, made.listener.ListenerArn, nil)

	if err := errors.Join(healthErr, ruleErr); err != nil {
		t.Fatal(err)
	}

	// The listener also has its default rule and the one made with it.
	if len(health) != requests || len(rules) != requests+2 {
		t.Errorf("%d targets and %d rules after %d requests", len(health), len(rules), requests)
	}
}
