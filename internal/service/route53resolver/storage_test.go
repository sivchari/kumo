package route53resolver

import "testing"

// Every answer is made from what storage returns, after its lock is released.
func TestMemoryStorage_KeepsItsOwnCopies(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	s := NewMemoryStorage()

	request := &CreateResolverEndpointRequest{
		Direction:        "OUTBOUND",
		SecurityGroupIDs: []string{"sg-1"},
		IPAddresses:      []IPAddressRequest{{SubnetID: "subnet-1"}},
	}

	created, err := s.CreateResolverEndpoint(ctx, request)
	if err != nil {
		t.Fatal(err)
	}

	// The caller changes all it was given and all it gave.
	created.Status, created.SecurityGroupIDs[0], created.IPAddresses[0].SubnetID = "BROKEN", "sg-2", "subnet-2"
	request.SecurityGroupIDs[0] = "sg-3"

	got, err := s.GetResolverEndpoint(ctx, created.ID)
	if err != nil {
		t.Fatal(err)
	}

	if got.Status != statusOperational || got.SecurityGroupIDs[0] != "sg-1" || got.IPAddresses[0].SubnetID != "subnet-1" {
		t.Errorf("endpoint = %s %v %s", got.Status, got.SecurityGroupIDs, got.IPAddresses[0].SubnetID)
	}

	if _, err := s.DeleteResolverEndpoint(ctx, created.ID); err != nil {
		t.Fatal(err)
	}

	if got.Status != statusOperational {
		t.Errorf("the endpoint read before the deletion is now %s", got.Status)
	}
}

func TestMemoryStorage_KeepsItsOwnRules(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	s := NewMemoryStorage()

	created, err := s.CreateResolverRule(ctx, &CreateResolverRuleRequest{TargetIPs: []TargetAddress{{IP: "10.0.0.1"}}})
	if err != nil {
		t.Fatal(err)
	}

	created.Name, created.TargetIPs[0].IP = "changed", "10.0.0.2"

	rules, _, err := s.ListResolverRules(ctx, 0, "")
	if err != nil {
		t.Fatal(err)
	}

	if rules[0].Name != "" || rules[0].TargetIPs[0].IP != "10.0.0.1" {
		t.Errorf("rule = %q %s", rules[0].Name, rules[0].TargetIPs[0].IP)
	}

	association, err := s.AssociateResolverRule(ctx, &AssociateResolverRuleRequest{ResolverRuleID: created.ID, VPCID: "vpc-1"})
	if err != nil {
		t.Fatal(err)
	}

	association.VPCID = "vpc-2"

	if _, err := s.DisassociateResolverRule(ctx, created.ID, "vpc-1"); err != nil {
		t.Errorf("the association moved: %v", err)
	}
}
