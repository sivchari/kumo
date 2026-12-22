package ec2

import (
	"context"
	"testing"
)

// Older versions terminated stop protected instances, so persisted state can
// hold a terminated instance with a protection, which the API cannot set up.
func TestTerminateInstances_ProtectedTerminatedInstance(t *testing.T) {
	t.Parallel()

	protections := map[string]func(*Instance){
		"stop":        func(i *Instance) { i.DisableAPIStop = true },
		"termination": func(i *Instance) { i.DisableAPITermination = true },
	}

	for name, protect := range protections {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			ctx := context.Background()
			store := NewMemoryStorage()

			instances, _, err := store.RunInstances(ctx, &RunInstancesRequest{ImageID: testImageID, MinCount: 2, MaxCount: 2})
			if err != nil {
				t.Fatal(err)
			}

			terminated, running := instances[0].InstanceID, instances[1].InstanceID

			if _, err := store.TerminateInstances(ctx, []string{terminated}); err != nil {
				t.Fatal(err)
			}

			protect(store.Instances[terminated])

			// Both are in the same zone, which the protection must not close.
			changes, err := store.TerminateInstances(ctx, []string{terminated, running})
			if err != nil {
				t.Fatalf("terminating again: %v", err)
			}

			if len(changes) != 2 || changes[1].PreviousState.Code != InstanceStateRunning {
				t.Errorf("changes = %+v, want the terminated and the running instance", changes)
			}

			if got := store.Instances[running].State.Code; got != InstanceStateTerminated {
				t.Errorf("state of the other instance = %d, want terminated", got)
			}
		})
	}
}
