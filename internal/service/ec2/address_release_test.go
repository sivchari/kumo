package ec2

import "testing"

// Releasing disassociates the address of a default VPC instance. A default VPC
// can only be set up here, since kumo creates none.
func TestReleaseAddress_Associated(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		defaultVPC bool
		toENI      bool
		want       string
	}{
		"instance of the default VPC":  {defaultVPC: true},
		"instance of another VPC":      {want: errCodeInvalidIPAddressInUse},
		"interface of another VPC":     {toENI: true, want: errCodeInvalidIPAddressInUse},
		"interface of the default VPC": {defaultVPC: true, toENI: true, want: errCodeInvalidIPAddressInUse},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			ctx := t.Context()
			store := NewMemoryStorage()
			subnet := newSubnetForTest(t, store, "10.0.1.0/24")
			store.Vpcs[subnet.VpcID].IsDefault = tt.defaultVPC

			instances, _, err := store.RunInstances(ctx, &RunInstancesRequest{
				ImageID: testImageID, MinCount: 1, MaxCount: 1, SubnetID: subnet.SubnetID,
			})
			if err != nil {
				t.Fatal(err)
			}

			eni, err := store.CreateNetworkInterface(ctx, &CreateNetworkInterfaceRequest{SubnetID: subnet.SubnetID})
			if err != nil {
				t.Fatal(err)
			}

			addr, err := store.AllocateAddress(ctx, &AllocateAddressRequest{})
			if err != nil {
				t.Fatal(err)
			}

			req := &AssociateAddressRequest{AllocationID: addr.AllocationID, InstanceID: instances[0].InstanceID}
			if tt.toENI {
				req.InstanceID, req.NetworkInterfaceID = "", eni.NetworkInterfaceID
			}

			if _, err := store.AssociateAddress(ctx, req); err != nil {
				t.Fatal(err)
			}

			if got := errCode(store.ReleaseAddress(ctx, addr.AllocationID, "", "")); got != tt.want {
				t.Fatalf("error code = %q, want %q", got, tt.want)
			}

			if tt.want == "" && instancePublicIPs(t, store, instances[0].InstanceID)[instances[0].InstanceID] != "" {
				t.Error("the instance kept the released address")
			}
		})
	}
}
