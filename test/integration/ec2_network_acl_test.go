//go:build integration

package integration

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	"github.com/aws/aws-sdk-go-v2/service/ec2/types"
	"github.com/sivchari/golden"
)

// Resource IDs that no test creates.
const (
	unknownVpcID        = "vpc-00000000000000000"
	unknownNetworkAclID = "acl-00000000000000000"
)

// networkAclGolden ignores the IDs of a network ACL, which differ between runs.
func networkAclGolden(t *testing.T) *golden.Golden {
	t.Helper()

	return golden.New(t, golden.WithIgnoreFields("NetworkAclId", "VpcId", "NetworkAclAssociationId", "SubnetId"))
}

// codeOnlyGolden ignores the message of an error, which names resource IDs.
func codeOnlyGolden(t *testing.T) *golden.Golden {
	t.Helper()

	return golden.New(t, golden.WithIgnoreFields("Message"))
}

func mustCreateSubnetIn(t *testing.T, client *ec2.Client, vpcID, cidr string) string {
	t.Helper()

	out, err := client.CreateSubnet(t.Context(), &ec2.CreateSubnetInput{
		VpcId: aws.String(vpcID), CidrBlock: aws.String(cidr),
	})
	if err != nil {
		t.Fatalf("failed to create subnet %s: %v", cidr, err)
	}

	id := aws.ToString(out.Subnet.SubnetId)

	t.Cleanup(func() {
		_, _ = client.DeleteSubnet(context.Background(), &ec2.DeleteSubnetInput{SubnetId: aws.String(id)})
	})

	return id
}

// createNetworkAcl creates a network ACL that is deleted when the test ends.
// Subnets created after it are deleted first, which frees it.
func createNetworkAcl(t *testing.T, client *ec2.Client, vpcID string, tags ...types.Tag) string {
	t.Helper()

	in := &ec2.CreateNetworkAclInput{VpcId: aws.String(vpcID)}
	if len(tags) > 0 {
		in.TagSpecifications = []types.TagSpecification{{ResourceType: types.ResourceTypeNetworkAcl, Tags: tags}}
	}

	out, err := client.CreateNetworkAcl(t.Context(), in)
	if err != nil {
		t.Fatal(err)
	}

	id := aws.ToString(out.NetworkAcl.NetworkAclId)

	t.Cleanup(func() {
		_, _ = client.DeleteNetworkAcl(context.Background(), &ec2.DeleteNetworkAclInput{NetworkAclId: aws.String(id)})
	})

	return id
}

// onlyNetworkAcl returns the one network ACL the filters select.
func onlyNetworkAcl(t *testing.T, client *ec2.Client, filters ...types.Filter) types.NetworkAcl {
	t.Helper()

	out, err := client.DescribeNetworkAcls(t.Context(), &ec2.DescribeNetworkAclsInput{Filters: filters})
	if err != nil {
		t.Fatal(err)
	}

	if len(out.NetworkAcls) != 1 {
		t.Fatalf("network ACLs of %+v = %d, want 1", filters, len(out.NetworkAcls))
	}

	return out.NetworkAcls[0]
}

// defaultNetworkAcl returns the default network ACL of the VPC, looked up as
// Terraform does.
func defaultNetworkAcl(t *testing.T, client *ec2.Client, vpcID string) types.NetworkAcl {
	t.Helper()

	return onlyNetworkAcl(t, client, filter("default", "true"), vpcIDFilter(vpcID))
}

// subnetAclAssociation returns the network ACL association of the subnet.
func subnetAclAssociation(t *testing.T, client *ec2.Client, subnetID string) types.NetworkAclAssociation {
	t.Helper()

	acl := onlyNetworkAcl(t, client, filter("association.subnet-id", subnetID))

	i := slices.IndexFunc(acl.Associations, func(a types.NetworkAclAssociation) bool {
		return aws.ToString(a.SubnetId) == subnetID
	})
	if i < 0 {
		t.Fatalf("associations of %s = %+v, want one of %s", aws.ToString(acl.NetworkAclId), acl.Associations, subnetID)
	}

	return acl.Associations[i]
}

func replaceAclAssociation(t *testing.T, client *ec2.Client, associationID, aclID string) string {
	t.Helper()

	out, err := client.ReplaceNetworkAclAssociation(t.Context(), &ec2.ReplaceNetworkAclAssociationInput{
		AssociationId: aws.String(associationID), NetworkAclId: aws.String(aclID),
	})
	if err != nil {
		t.Fatal(err)
	}

	return aws.ToString(out.NewAssociationId)
}

// aclEntry is a rule allowing the protocol from or to the IPv4 range.
func aclEntry(aclID string, number int32, egress bool, protocol, cidr string) *ec2.CreateNetworkAclEntryInput {
	return &ec2.CreateNetworkAclEntryInput{
		NetworkAclId: aws.String(aclID),
		RuleNumber:   aws.Int32(number),
		Egress:       aws.Bool(egress),
		Protocol:     aws.String(protocol),
		RuleAction:   types.RuleActionAllow,
		CidrBlock:    aws.String(cidr),
	}
}

func tcpEntry(aclID string, number, port int32, cidr string) *ec2.CreateNetworkAclEntryInput {
	in := aclEntry(aclID, number, false, "6", cidr)
	in.PortRange = &types.PortRange{From: aws.Int32(port), To: aws.Int32(port)}

	return in
}

func mustCreateAclEntry(t *testing.T, client *ec2.Client, in *ec2.CreateNetworkAclEntryInput) {
	t.Helper()

	if _, err := client.CreateNetworkAclEntry(t.Context(), in); err != nil {
		t.Fatalf("create entry %d: %v", aws.ToInt32(in.RuleNumber), err)
	}
}

// entryKeys are the directions and numbers of the entries, in order.
func entryKeys(entries []types.NetworkAclEntry) []string {
	keys := make([]string, 0, len(entries))

	for _, e := range entries {
		direction := "ingress"
		if aws.ToBool(e.Egress) {
			direction = "egress"
		}

		keys = append(keys, direction+" "+strconv.Itoa(int(aws.ToInt32(e.RuleNumber))))
	}

	return keys
}

// A VPC comes with a default network ACL, which every new subnet is associated
// with.
func TestEC2_NetworkAcl_Default(t *testing.T) {
	client := newEC2Client(t)
	ctx := t.Context()
	vpcID := newTestVpc(t, client, "10.150.0.0/16")
	acl := defaultNetworkAcl(t, client, vpcID)
	aclID := aws.ToString(acl.NetworkAclId)

	networkAclGolden(t).Assert(t.Name()+"_default", acl)

	subnetID := mustCreateSubnetIn(t, client, vpcID, "10.150.1.0/24")

	associated := defaultNetworkAcl(t, client, vpcID)
	networkAclGolden(t).Assert(t.Name()+"_associated", associated.Associations)

	if got := subnetAclAssociation(t, client, subnetID); aws.ToString(got.NetworkAclId) != aclID {
		t.Errorf("association = %+v, want the default ACL %s", got, aclID)
	}

	_, err := client.DeleteNetworkAcl(ctx, &ec2.DeleteNetworkAclInput{NetworkAclId: aws.String(aclID)})
	codeOnlyGolden(t).Assert(t.Name()+"_delete", asEC2APIError(t, err))

	if _, err := client.DeleteSubnet(ctx, &ec2.DeleteSubnetInput{SubnetId: aws.String(subnetID)}); err != nil {
		t.Fatal(err)
	}

	if got := defaultNetworkAcl(t, client, vpcID).Associations; len(got) != 0 {
		t.Errorf("associations after the subnet is deleted = %+v, want none", got)
	}
}

// DeleteVpc takes the default network ACL with it.
func TestEC2_DeleteVpc_DefaultNetworkAcl(t *testing.T) {
	client := newEC2Client(t)
	ctx := t.Context()
	vpcID := newTestVpc(t, client, "10.160.0.0/16")
	aclID := aws.ToString(defaultNetworkAcl(t, client, vpcID).NetworkAclId)

	if _, err := client.DeleteVpc(ctx, &ec2.DeleteVpcInput{VpcId: aws.String(vpcID)}); err != nil {
		t.Fatal(err)
	}

	_, err := client.DescribeNetworkAcls(ctx, &ec2.DescribeNetworkAclsInput{NetworkAclIds: []string{aclID}})
	codeOnlyGolden(t).Assert(t.Name(), asEC2APIError(t, err))
}

func TestEC2_NetworkAcl_CreateDelete(t *testing.T) {
	client := newEC2Client(t)
	ctx := t.Context()
	vpcID := newTestVpc(t, client, "10.151.0.0/16")

	created, err := client.CreateNetworkAcl(ctx, &ec2.CreateNetworkAclInput{
		VpcId: aws.String(vpcID),
		TagSpecifications: []types.TagSpecification{{
			ResourceType: types.ResourceTypeNetworkAcl,
			Tags:         []types.Tag{{Key: aws.String("Name"), Value: aws.String("kumo-acl")}},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}

	aclID := aws.ToString(created.NetworkAcl.NetworkAclId)
	input := &ec2.DeleteNetworkAclInput{NetworkAclId: aws.String(aclID)}

	t.Cleanup(func() { _, _ = client.DeleteNetworkAcl(context.Background(), input) })

	networkAclGolden(t).Assert(t.Name()+"_create", created.NetworkAcl)

	tags, err := client.DescribeTags(ctx, &ec2.DescribeTagsInput{Filters: []types.Filter{filter("resource-id", aclID)}})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ResourceId")).Assert(t.Name()+"_tags", tags.Tags)

	_, err = client.DeleteVpc(ctx, &ec2.DeleteVpcInput{VpcId: aws.String(vpcID)})
	golden.New(t).Assert(t.Name()+"_delete_vpc", asEC2APIError(t, err))

	subnetID := mustCreateSubnetIn(t, client, vpcID, "10.151.1.0/24")
	associationID := replaceAclAssociation(t, client,
		aws.ToString(subnetAclAssociation(t, client, subnetID).NetworkAclAssociationId), aclID)

	_, err = client.DeleteNetworkAcl(ctx, input)
	codeOnlyGolden(t).Assert(t.Name()+"_in_use", asEC2APIError(t, err))

	replaceAclAssociation(t, client, associationID,
		aws.ToString(defaultNetworkAcl(t, client, vpcID).NetworkAclId))

	if _, err := client.DeleteNetworkAcl(ctx, input); err != nil {
		t.Fatal(err)
	}

	_, err = client.DeleteNetworkAcl(ctx, input)
	codeOnlyGolden(t).Assert(t.Name()+"_delete_gone", asEC2APIError(t, err))

	_, err = client.DescribeNetworkAcls(ctx, &ec2.DescribeNetworkAclsInput{NetworkAclIds: []string{aclID}})
	codeOnlyGolden(t).Assert(t.Name()+"_describe_gone", asEC2APIError(t, err))

	_, err = client.CreateNetworkAcl(ctx, &ec2.CreateNetworkAclInput{VpcId: aws.String(unknownVpcID)})
	golden.New(t).Assert(t.Name()+"_unknown_vpc", asEC2APIError(t, err))
}

func TestEC2_NetworkAcl_ClientToken(t *testing.T) {
	client := newEC2Client(t)
	ctx := t.Context()
	vpcID := newTestVpc(t, client, "10.186.0.0/16")

	input := &ec2.CreateNetworkAclInput{VpcId: aws.String(vpcID), ClientToken: aws.String(uniqueName("acl"))}

	create := func() string {
		t.Helper()

		out, err := client.CreateNetworkAcl(ctx, input)
		if err != nil {
			t.Fatal(err)
		}

		return aws.ToString(out.NetworkAcl.NetworkAclId)
	}

	first := create()
	t.Cleanup(func() {
		_, _ = client.DeleteNetworkAcl(context.Background(), &ec2.DeleteNetworkAclInput{NetworkAclId: aws.String(first)})
	})

	if retried := create(); retried != first {
		t.Errorf("retry with the same client token made %s, want %s", retried, first)
	}

	input.TagSpecifications = []types.TagSpecification{{
		ResourceType: types.ResourceTypeNetworkAcl,
		Tags:         []types.Tag{{Key: aws.String("Name"), Value: aws.String("other")}},
	}}
	_, err := client.CreateNetworkAcl(ctx, input)
	golden.New(t).Assert(t.Name()+"_mismatch", asEC2APIError(t, err))
}

func TestEC2_NetworkAclEntry(t *testing.T) {
	client := newEC2Client(t)
	ctx := t.Context()
	aclID := createNetworkAcl(t, client, newTestVpc(t, client, "10.152.0.0/16"))

	// kumo's CLI sends a protocol by name, and AWS stores ranges without host bits.
	udp := aclEntry(aclID, 110, false, "udp", "10.0.0.18/24")
	udp.PortRange = &types.PortRange{From: aws.Int32(53), To: aws.Int32(54)}

	icmp := aclEntry(aclID, 100, true, "1", "0.0.0.0/0")
	icmp.IcmpTypeCode = &types.IcmpTypeCode{Code: aws.Int32(-1), Type: aws.Int32(8)}

	ipv6 := aclEntry(aclID, 101, true, "-1", "")
	ipv6.CidrBlock, ipv6.Ipv6CidrBlock = nil, aws.String("::/0")
	// Ports do not restrict all protocols.
	ipv6.PortRange = &types.PortRange{From: aws.Int32(1), To: aws.Int32(2)}

	// Inbound and outbound rules are numbered apart.
	outbound := tcpEntry(aclID, 120, 443, "0.0.0.0/0")
	outbound.Egress = aws.Bool(true)

	for _, in := range []*ec2.CreateNetworkAclEntryInput{tcpEntry(aclID, 120, 80, "10.1.0.0/16"), udp, icmp, ipv6, outbound} {
		mustCreateAclEntry(t, client, in)
	}

	entries := func() []types.NetworkAclEntry {
		return onlyNetworkAcl(t, client, filter("network-acl-id", aclID)).Entries
	}

	golden.New(t).Assert(t.Name()+"_entries", entries())
	golden.New(t).Assert(t.Name()+"_order", entryKeys(entries()))

	// An identical entry is accepted, a different one with its number is not.
	mustCreateAclEntry(t, client, udp)

	_, err := client.CreateNetworkAclEntry(ctx, tcpEntry(aclID, 120, 81, "10.1.0.0/16"))
	golden.New(t).Assert(t.Name()+"_exists", asEC2APIError(t, err))

	replace := &ec2.ReplaceNetworkAclEntryInput{
		NetworkAclId: aws.String(aclID), RuleNumber: aws.Int32(120), Egress: aws.Bool(false),
		Protocol: aws.String("all"), RuleAction: types.RuleActionDeny, CidrBlock: aws.String("10.2.0.0/16"),
	}
	if _, err := client.ReplaceNetworkAclEntry(ctx, replace); err != nil {
		t.Fatal(err)
	}

	golden.New(t).Assert(t.Name()+"_replaced", entries())

	replace.RuleNumber = aws.Int32(500)
	_, err = client.ReplaceNetworkAclEntry(ctx, replace)
	golden.New(t).Assert(t.Name()+"_replace_missing", asEC2APIError(t, err))

	remove := &ec2.DeleteNetworkAclEntryInput{
		NetworkAclId: aws.String(aclID), RuleNumber: aws.Int32(110), Egress: aws.Bool(false),
	}
	if _, err := client.DeleteNetworkAclEntry(ctx, remove); err != nil {
		t.Fatal(err)
	}

	// The outbound rule goes, not the inbound one of the same number.
	if _, err := client.DeleteNetworkAclEntry(ctx, &ec2.DeleteNetworkAclEntryInput{
		NetworkAclId: aws.String(aclID), RuleNumber: aws.Int32(120), Egress: aws.Bool(true),
	}); err != nil {
		t.Fatal(err)
	}

	golden.New(t).Assert(t.Name()+"_deleted", entryKeys(entries()))

	_, err = client.DeleteNetworkAclEntry(ctx, remove)
	golden.New(t).Assert(t.Name()+"_delete_missing", asEC2APIError(t, err))

	remove.NetworkAclId = aws.String(unknownNetworkAclID)
	_, err = client.DeleteNetworkAclEntry(ctx, remove)
	golden.New(t).Assert(t.Name()+"_unknown_acl", asEC2APIError(t, err))
}

func TestEC2_NetworkAclEntry_Invalid(t *testing.T) {
	client := newEC2Client(t)
	ctx := t.Context()
	aclID := createNetworkAcl(t, client, newTestVpc(t, client, "10.153.0.0/16"))

	cases := map[string]func(*ec2.CreateNetworkAclEntryInput){
		"rule number zero":     func(in *ec2.CreateNetworkAclEntryInput) { in.RuleNumber = aws.Int32(0) },
		"rule number reserved": func(in *ec2.CreateNetworkAclEntryInput) { in.RuleNumber = aws.Int32(32767) },
		"rule action":          func(in *ec2.CreateNetworkAclEntryInput) { in.RuleAction = "permit" },
		"protocol":             func(in *ec2.CreateNetworkAclEntryInput) { in.Protocol = aws.String("256") },
		"tcp without ports":    func(in *ec2.CreateNetworkAclEntryInput) { in.PortRange = nil },
		"ports reversed": func(in *ec2.CreateNetworkAclEntryInput) {
			in.PortRange = &types.PortRange{From: aws.Int32(2), To: aws.Int32(1)}
		},
		"icmp without type": func(in *ec2.CreateNetworkAclEntryInput) { in.Protocol = aws.String("1") },
		"no range":          func(in *ec2.CreateNetworkAclEntryInput) { in.CidrBlock = nil },
		"two ranges":        func(in *ec2.CreateNetworkAclEntryInput) { in.Ipv6CidrBlock = aws.String("::/0") },
		"malformed range":   func(in *ec2.CreateNetworkAclEntryInput) { in.CidrBlock = aws.String("10.0.0.0") },
	}

	got := make(map[string]ec2APIError, len(cases))

	for name, change := range cases {
		in := tcpEntry(aclID, 100, 80, "10.1.0.0/16")
		change(in)

		_, err := client.CreateNetworkAclEntry(ctx, in)
		got[name] = asEC2APIError(t, err)
	}

	// The rule denying everything else cannot be removed.
	_, err := client.DeleteNetworkAclEntry(ctx, &ec2.DeleteNetworkAclEntryInput{
		NetworkAclId: aws.String(aclID), RuleNumber: aws.Int32(32767), Egress: aws.Bool(false),
	})
	got["delete the last rule"] = asEC2APIError(t, err)

	golden.New(t).Assert(t.Name()+"_errors", got)
}

func TestEC2_NetworkAclAssociation(t *testing.T) {
	client := newEC2Client(t)
	ctx := t.Context()
	vpcID := newTestVpc(t, client, "10.154.0.0/16")
	aclID := createNetworkAcl(t, client, vpcID)
	otherAclID := createNetworkAcl(t, client, newTestVpc(t, client, "10.155.0.0/16"))
	subnetID := mustCreateSubnetIn(t, client, vpcID, "10.154.1.0/24")

	original := aws.ToString(subnetAclAssociation(t, client, subnetID).NetworkAclAssociationId)
	replaced := replaceAclAssociation(t, client, original, aclID)

	got := subnetAclAssociation(t, client, subnetID)
	if replaced == original || aws.ToString(got.NetworkAclAssociationId) != replaced ||
		aws.ToString(got.NetworkAclId) != aclID {
		t.Errorf("association after replacing %s = %+v, want %s with %s", original, got, replaced, aclID)
	}

	if again := replaceAclAssociation(t, client, replaced, aclID); again != replaced {
		t.Errorf("association after replacing with the same ACL = %s, want %s", again, replaced)
	}

	for name, in := range map[string]struct{ associationID, aclID string }{
		"_stale":       {original, aclID},
		"_unknown_acl": {replaced, unknownNetworkAclID},
		"_other_vpc":   {replaced, otherAclID},
	} {
		_, err := client.ReplaceNetworkAclAssociation(ctx, &ec2.ReplaceNetworkAclAssociationInput{
			AssociationId: aws.String(in.associationID), NetworkAclId: aws.String(in.aclID),
		})
		codeOnlyGolden(t).Assert(t.Name()+name, asEC2APIError(t, err))
	}

	if _, err := client.DeleteSubnet(ctx, &ec2.DeleteSubnetInput{SubnetId: aws.String(subnetID)}); err != nil {
		t.Fatal(err)
	}

	if left := onlyNetworkAcl(t, client, filter("network-acl-id", aclID)).Associations; len(left) != 0 {
		t.Errorf("associations after the subnet is deleted = %+v, want none", left)
	}
}

func TestEC2_DescribeNetworkAcls_Filters(t *testing.T) {
	client := newEC2Client(t)
	ctx := t.Context()
	vpcID := newTestVpc(t, client, "10.156.0.0/16")
	custom := createNetworkAcl(t, client, vpcID, types.Tag{Key: aws.String("Name"), Value: aws.String("web")})
	defaultID := aws.ToString(defaultNetworkAcl(t, client, vpcID).NetworkAclId)
	subnetID := mustCreateSubnetIn(t, client, vpcID, "10.156.1.0/24")
	associationID := replaceAclAssociation(t, client,
		aws.ToString(subnetAclAssociation(t, client, subnetID).NetworkAclAssociationId), custom)

	mustCreateAclEntry(t, client, tcpEntry(custom, 200, 443, "10.3.0.0/16"))

	icmp := aclEntry(custom, 210, true, "1", "10.4.0.0/16")
	icmp.IcmpTypeCode = &types.IcmpTypeCode{Code: aws.Int32(0), Type: aws.Int32(8)}
	mustCreateAclEntry(t, client, icmp)

	ipv6 := aclEntry(custom, 220, true, "-1", "")
	ipv6.CidrBlock, ipv6.Ipv6CidrBlock = nil, aws.String("2001:db8::/32")
	mustCreateAclEntry(t, client, ipv6)

	aliases := map[string]string{custom: "custom", defaultID: "default"}
	cases := map[string]types.Filter{
		"default":                    filter("default", "true"),
		"not default":                filter("default", "false"),
		"association.subnet-id":      filter("association.subnet-id", subnetID),
		"association.association-id": filter("association.association-id", associationID),
		"association.network-acl-id": filter("association.network-acl-id", custom),
		"entry.cidr":                 filter("entry.cidr", "10.3.0.0/16"),
		"entry.egress":               filter("entry.egress", "true"),
		"entry.icmp.code":            filter("entry.icmp.code", "0"),
		"entry.icmp.type":            filter("entry.icmp.type", "8"),
		"entry.ipv6-cidr":            filter("entry.ipv6-cidr", "2001:db8::/32"),
		"entry.port-range.from":      filter("entry.port-range.from", "443"),
		"entry.port-range.to":        filter("entry.port-range.to", "443"),
		"entry.protocol name":        filter("entry.protocol", "tcp"),
		"entry.protocol number":      filter("entry.protocol", "6"),
		"entry.rule-action":          filter("entry.rule-action", "allow"),
		"entry.rule-number":          filter("entry.rule-number", "100"),
		"network-acl-id":             filter("network-acl-id", custom),
		"owner-id":                   filter("owner-id", testAccountID),
		"tag":                        filter("tag:Name", "web"),
		"tag-key":                    filter("tag-key", "Name"),
		"nothing":                    filter("entry.port-range.from", "1"),
	}

	got := make(map[string][]string, len(cases))

	for name, f := range cases {
		out, err := client.DescribeNetworkAcls(ctx, &ec2.DescribeNetworkAclsInput{
			Filters: []types.Filter{vpcIDFilter(vpcID), f},
		})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}

		got[name] = []string{}
		for _, acl := range out.NetworkAcls {
			got[name] = append(got[name], aliases[aws.ToString(acl.NetworkAclId)])
		}

		slices.Sort(got[name])
	}

	golden.New(t).Assert(t.Name()+"_matches", got)

	_, err := client.DescribeNetworkAcls(ctx, &ec2.DescribeNetworkAclsInput{
		Filters: []types.Filter{filter("entry.name", "web")},
	})
	golden.New(t).Assert(t.Name()+"_unknown_filter", asEC2APIError(t, err))
}

func TestEC2_DescribeNetworkAcls_Pages(t *testing.T) {
	client := newEC2Client(t)
	ctx := t.Context()
	vpcID := newTestVpc(t, client, "10.157.0.0/16")

	// With the default one the VPC has six network ACLs.
	for range 5 {
		createNetworkAcl(t, client, vpcID)
	}

	input := &ec2.DescribeNetworkAclsInput{Filters: []types.Filter{vpcIDFilter(vpcID)}, MaxResults: aws.Int32(5)}

	var (
		sizes []int
		ids   []string
	)

	for {
		out, err := client.DescribeNetworkAcls(ctx, input)
		if err != nil {
			t.Fatal(err)
		}

		sizes = append(sizes, len(out.NetworkAcls))
		for _, acl := range out.NetworkAcls {
			ids = append(ids, aws.ToString(acl.NetworkAclId))
		}

		if out.NextToken == nil {
			break
		}

		input.NextToken = out.NextToken
	}

	golden.New(t).Assert(t.Name()+"_sizes", sizes)

	slices.Sort(ids)

	if n := len(slices.Compact(ids)); n != 6 {
		t.Errorf("distinct network ACLs over the pages = %d, want 6", n)
	}

	input.MaxResults, input.NextToken = aws.Int32(4), nil
	_, err := client.DescribeNetworkAcls(ctx, input)
	golden.New(t).Assert(t.Name()+"_max_results", asEC2APIError(t, err))

	if !strings.Contains(err.Error(), "4") {
		t.Errorf("error %q does not name the refused size", err)
	}
}
