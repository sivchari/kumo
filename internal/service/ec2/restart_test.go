package ec2

import "testing"

// After a restart, listing every instance reports the changes made since.
func TestDescribeInstances_AfterRestart(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	dir := t.TempDir()
	store := NewMemoryStorage(WithDataDir(dir))

	instances, _, err := store.RunInstances(ctx, &RunInstancesRequest{ImageID: testImageID, MinCount: 1, MaxCount: 1})
	if err != nil {
		t.Fatal(err)
	}

	id := instances[0].InstanceID

	if err := store.Close(); err != nil {
		t.Fatal(err)
	}

	reloaded := NewMemoryStorage(WithDataDir(dir))

	t.Cleanup(func() {
		if err := reloaded.Close(); err != nil {
			t.Error(err)
		}
	})

	addr, err := reloaded.AllocateAddress(ctx, &AllocateAddressRequest{})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := reloaded.AssociateAddress(ctx, &AssociateAddressRequest{AllocationID: addr.AllocationID, InstanceID: id}); err != nil {
		t.Fatal(err)
	}

	if _, err := reloaded.StopInstances(ctx, []string{id}); err != nil {
		t.Fatal(err)
	}

	reservations, err := reloaded.DescribeInstances(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}

	if len(reservations) != 1 || len(reservations[0].Instances) != 1 {
		t.Fatalf("reservations = %+v, want the one instance", reservations)
	}

	got := reservations[0].Instances[0]
	if got.State.Code != InstanceStateStopped || got.PublicIPAddress != addr.PublicIP {
		t.Errorf("state %d, public IP %q; want state %d, public IP %q",
			got.State.Code, got.PublicIPAddress, InstanceStateStopped, addr.PublicIP)
	}
}
