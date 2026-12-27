package ec2

import (
	"slices"
	"testing"
)

// EC2 takes any parameter but the Region or zone that differs as a mismatch.
func TestCreateEgressOnlyInternetGateway_TokenWithOtherTags(t *testing.T) {
	t.Parallel()

	store := NewMemoryStorage()
	svc := New(store)

	vpc, err := store.CreateVpc(t.Context(), &CreateVpcRequest{CidrBlock: cidrTenSlash16})
	if err != nil {
		t.Fatal(err)
	}

	request := func(value string) map[string]string {
		params := map[string]string{"VpcId": vpc.VpcID, "ClientToken": "token"}
		if value != "" {
			params["TagSpecification.1.ResourceType"] = resourceTypeEgressOnlyGateway
			params["TagSpecification.1.Tag.1.Key"] = "purpose"
			params["TagSpecification.1.Tag.1.Value"] = value
		}

		return params
	}

	assertEC2OK(t, queryEC2(t, svc.CreateEgressOnlyInternetGateway, request("first")))
	assertEC2OK(t, queryEC2(t, svc.CreateEgressOnlyInternetGateway, request("first")))

	for _, value := range []string{changedValue, ""} {
		assertEC2Error(t, queryEC2(t, svc.CreateEgressOnlyInternetGateway, request(value)),
			errCodeIdempotentParameterMismatch)
	}

	gateways, err := store.DescribeEgressOnlyInternetGateways(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}

	if len(gateways) != 1 || !slices.Equal(gateways[0].Tags, []Tag{{Key: "purpose", Value: "first"}}) {
		t.Errorf("gateways = %+v, want one with the first tags", gateways)
	}
}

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

	request := &CreateEgressOnlyInternetGatewayRequest{VpcID: vpc.VpcID}

	kept, err := store.CreateEgressOnlyInternetGateway(ctx, request)
	if err != nil {
		t.Fatal(err)
	}

	lost, err := store.CreateEgressOnlyInternetGateway(ctx, request)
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
