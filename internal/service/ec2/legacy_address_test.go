package ec2

import (
	"context"
	"testing"
)

// legacyInstance runs an instance in a subnet with a public IP address, then
// rewrites it as versions that did not record the setting stored it.
func legacyInstance(t *testing.T, store *MemoryStorage, state InstanceState) *Instance {
	t.Helper()

	ctx := context.Background()

	vpc, err := store.CreateVpc(ctx, &CreateVpcRequest{CidrBlock: "10.0.0.0/16"})
	if err != nil {
		t.Fatal(err)
	}

	subnet, err := store.CreateSubnet(ctx, &CreateSubnetRequest{VpcID: vpc.VpcID, CidrBlock: "10.0.1.0/24"})
	if err != nil {
		t.Fatal(err)
	}

	public := true

	instances, _, err := store.RunInstances(ctx, &RunInstancesRequest{
		ImageID: testImageID, MinCount: 1, MaxCount: 1, SubnetID: subnet.SubnetID,
		Launch: LaunchSettings{Network: LaunchNetwork{AssociatePublicIP: &public}},
	})
	if err != nil {
		t.Fatal(err)
	}

	inst := store.Instances[instances[0].InstanceID]
	inst.State = state
	inst.AutoAssignPublicIP = false

	return inst
}

// reload returns the storage that reads what the given one stores.
func reload(t *testing.T, store *MemoryStorage) *MemoryStorage {
	t.Helper()

	data, err := store.MarshalJSON()
	if err != nil {
		t.Fatal(err)
	}

	out := NewMemoryStorage()
	if err := out.UnmarshalJSON(data); err != nil {
		t.Fatal(err)
	}

	return out
}

func TestUnmarshalJSON_ReleasesStaleAddresses(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		state   InstanceState
		elastic bool
		keeps   bool
	}{
		"running":         {state: InstanceState{Code: InstanceStateRunning, Name: InstanceStateNameRunning}, keeps: true},
		"stopped":         {state: InstanceState{Code: InstanceStateStopped, Name: InstanceStateNameStopped}},
		"stopped elastic": {state: InstanceState{Code: InstanceStateStopped, Name: InstanceStateNameStopped}, elastic: true, keeps: true},
		"terminated":      {state: InstanceState{Code: InstanceStateTerminated, Name: InstanceStateNameTerminated}},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			store := NewMemoryStorage()
			inst := legacyInstance(t, store, tt.state)

			if tt.elastic {
				inst.PublicIPAddress = "52.0.0.1"
				store.Addresses["eipalloc-1"] = &Address{AllocationID: "eipalloc-1", PublicIP: "52.0.0.1", InstanceID: inst.InstanceID}
			}

			held := inst.PublicIPAddress

			want := ""
			if tt.keeps {
				want = held
			}

			if got := reload(t, store).Instances[inst.InstanceID].PublicIPAddress; got != want {
				t.Errorf("public IP after loading = %q, want %q", got, want)
			}
		})
	}
}

// The address a running instance holds shows that EC2 assigns it one, so it
// gets a new one after giving that up to a stop or to an Elastic IP address.
func TestAutoAssignPublicIP_LegacyRunningInstance(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	cycles := map[string]func(t *testing.T, store *MemoryStorage, id string){
		"stop and start": func(t *testing.T, store *MemoryStorage, id string) {
			t.Helper()

			if _, err := store.StopInstances(ctx, []string{id}); err != nil {
				t.Fatal(err)
			}

			if got := store.Instances[id].PublicIPAddress; got != "" {
				t.Errorf("public IP of the stopped instance = %q, want none", got)
			}

			if _, err := store.StartInstances(ctx, []string{id}); err != nil {
				t.Fatal(err)
			}
		},
		"associate and disassociate": func(t *testing.T, store *MemoryStorage, id string) {
			t.Helper()

			addr, err := store.AllocateAddress(ctx, &AllocateAddressRequest{})
			if err != nil {
				t.Fatal(err)
			}

			association, err := store.AssociateAddress(ctx, &AssociateAddressRequest{AllocationID: addr.AllocationID, InstanceID: id})
			if err != nil {
				t.Fatal(err)
			}

			if err := store.DisassociateAddress(ctx, association, ""); err != nil {
				t.Fatal(err)
			}
		},
	}

	for name, cycle := range cycles {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			store := NewMemoryStorage()
			inst := legacyInstance(t, store, InstanceState{Code: InstanceStateRunning, Name: InstanceStateNameRunning})
			held := inst.PublicIPAddress
			loaded := reload(t, store)

			cycle(t, loaded, inst.InstanceID)

			if got := loaded.Instances[inst.InstanceID].PublicIPAddress; got == "" || got == held {
				t.Errorf("public IP = %q, want a new one in place of %q", got, held)
			}
		})
	}
}

// A stopped instance that lost its stale address on loading gets a new one when
// it starts.
func TestStartInstances_LegacyStoppedInstance(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	store := NewMemoryStorage()
	inst := legacyInstance(t, store, InstanceState{Code: InstanceStateStopped, Name: InstanceStateNameStopped})
	stale := inst.PublicIPAddress
	loaded := reload(t, store)

	if _, err := loaded.StartInstances(ctx, []string{inst.InstanceID}); err != nil {
		t.Fatal(err)
	}

	if got := loaded.Instances[inst.InstanceID].PublicIPAddress; got == "" || got == stale {
		t.Errorf("public IP after the start = %q, want a new one in place of %q", got, stale)
	}
}
