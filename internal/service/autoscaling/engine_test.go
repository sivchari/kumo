package autoscaling

import (
	"context"
	"sync"
	"testing"
)

// fakeTargets is a load balancer that records its targets and runs a hook
// while a registration is in progress.
type fakeTargets struct {
	mu         sync.Mutex
	targets    map[string]bool
	onRegister func()
}

func (f *fakeTargets) CheckTargetGroups(context.Context, []string) error {
	return nil
}

func (f *fakeTargets) RegisterInstance(_ context.Context, arn, id string) error {
	if hook := f.onRegister; hook != nil {
		f.onRegister = nil

		hook()
	}

	f.mu.Lock()
	defer f.mu.Unlock()

	f.targets[arn+" "+id] = true

	return nil
}

func (f *fakeTargets) DeregisterInstance(_ context.Context, arn, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	delete(f.targets, arn+" "+id)

	return nil
}

// A request that runs while a registration is in progress must not leave the
// target registered.
func TestRegister_RequestDuringRegistrationLeavesNoTarget(t *testing.T) {
	t.Parallel()

	const arn = "arn:aws:elasticloadbalancing:us-east-1:000000000000:targetgroup/web/1"

	tests := []struct {
		name   string
		during func(*fixture) error
	}{
		{name: "detach", during: func(f *fixture) error {
			return f.service.detach(f.t.Context(), testGroup, []string{arn})
		}},
		{name: "terminate", during: func(f *fixture) error {
			_, err := f.storage.TerminateInstance(f.t.Context(), "i-1", true)

			return err
		}},
		{name: "delete the group", during: func(f *fixture) error {
			_, err := f.storage.DeleteGroup(f.t.Context(), testGroup, true)

			return err
		}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			f := newFixture(t, 1)
			targets := &fakeTargets{targets: map[string]bool{}}
			f.service.SetDependencies(nil, targets, nil)
			f.reconcile()

			targets.onRegister = func() {
				if err := tt.during(f); err != nil {
					t.Error(err)
				}
			}

			if err := f.service.attach(t.Context(), testGroup, []string{arn}); err != nil {
				t.Fatal(err)
			}

			if len(targets.targets) != 0 {
				t.Errorf("targets left registered: %v", targets.targets)
			}
		})
	}
}
