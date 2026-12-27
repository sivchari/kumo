package ec2

import "testing"

// A restart keeps the gateways, their tags and the loss of the deleted ones.
func TestEgressOnlyInternetGateway_AfterRestart(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	dir := t.TempDir()
	store := NewMemoryStorage(WithDataDir(dir))

	vpc, err := store.CreateVpc(ctx, &CreateVpcRequest{CidrBlock: cidrTenSlash16})
	if err != nil {
		t.Fatal(err)
	}

	kept, err := store.CreateEgressOnlyInternetGateway(ctx, vpc.VpcID, "")
	if err != nil {
		t.Fatal(err)
	}

	lost, err := store.CreateEgressOnlyInternetGateway(ctx, vpc.VpcID, "")
	if err != nil {
		t.Fatal(err)
	}

	if err := store.CreateTags(ctx, []string{kept.EgressOnlyInternetGatewayID}, []Tag{{Key: "survivor", Value: "yes"}}); err != nil {
		t.Fatal(err)
	}

	if err := store.DeleteEgressOnlyInternetGateway(ctx, lost.EgressOnlyInternetGatewayID); err != nil {
		t.Fatal(err)
	}

	if err := store.Close(); err != nil {
		t.Fatal(err)
	}

	reloaded := NewMemoryStorage(WithDataDir(dir))

	t.Cleanup(func() {
		if err := reloaded.Close(); err != nil {
			t.Error(err)
		}
	})

	gateways, err := reloaded.DescribeEgressOnlyInternetGateways(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}

	if len(gateways) != 1 || gateways[0].EgressOnlyInternetGatewayID != kept.EgressOnlyInternetGatewayID ||
		len(gateways[0].Tags) != 1 {
		t.Fatalf("gateways = %+v, want the kept one with its tag", gateways)
	}

	for id, want := range map[string]bool{kept.EgressOnlyInternetGatewayID: false, lost.EgressOnlyInternetGatewayID: true} {
		if got := reloaded.targetUnreachableLocked(vpc.VpcID, &RouteTarget{EgressOnlyInternetGatewayID: id}); got != want {
			t.Errorf("gateway %s unreachable = %t, want %t", id, got, want)
		}
	}
}
