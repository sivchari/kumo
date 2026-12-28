//go:build integration

package integration

import (
	"slices"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	"github.com/aws/aws-sdk-go-v2/service/ec2/types"
	"github.com/sivchari/golden"
)

func TestEC2_VpcCidrBlockAssociation(t *testing.T) {
	client := newEC2Client(t)
	vpcID := newTestVpc(t, client, "10.170.0.0/16")
	ignore := golden.WithIgnoreFields("VpcId", "AssociationId", "OwnerId", "ResultMetadata")

	associated, err := client.AssociateVpcCidrBlock(t.Context(), &ec2.AssociateVpcCidrBlockInput{
		VpcId: aws.String(vpcID), CidrBlock: aws.String("10.171.0.0/16"),
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, ignore).Assert(t.Name()+"_associate", associated)

	associationID := aws.ToString(associated.CidrBlockAssociation.AssociationId)
	described := describeVpcByFilter(t, client, "cidr-block-association.association-id", associationID)
	golden.New(t, ignore).Assert(t.Name()+"_describe", described.CidrBlockAssociationSet)

	want := make([]string, 0, len(described.CidrBlockAssociationSet))
	for _, a := range described.CidrBlockAssociationSet {
		want = append(want, aws.ToString(a.AssociationId))
	}

	var held []string

	ids, _ := cloudControlVPC(t, vpcID)["CidrBlockAssociations"].([]any)
	for _, id := range ids {
		s, _ := id.(string)
		held = append(held, s)
	}

	if !slices.Equal(held, want) {
		t.Errorf("CidrBlockAssociations = %v, want %v", held, want)
	}

	subnetID := mustCreateSubnetIn(t, client, vpcID, "10.171.1.0/24")

	_, err = client.DisassociateVpcCidrBlock(t.Context(), &ec2.DisassociateVpcCidrBlockInput{
		AssociationId: aws.String(associationID),
	})
	golden.New(t).Assert(t.Name()+"_in_use", asEC2APIErrorMasked(t, err, vpcID))

	_, err = client.DisassociateVpcCidrBlock(t.Context(), &ec2.DisassociateVpcCidrBlockInput{
		AssociationId: aws.String(want[0]),
	})
	golden.New(t).Assert(t.Name()+"_primary", asEC2APIErrorMasked(t, err, want[0]))

	_, err = client.AssociateVpcCidrBlock(t.Context(), &ec2.AssociateVpcCidrBlockInput{
		VpcId: aws.String(vpcID), CidrBlock: aws.String("192.168.0.0/16"),
	})
	golden.New(t).Assert(t.Name()+"_restricted", asEC2APIError(t, err))

	if _, err := client.DeleteSubnet(t.Context(), &ec2.DeleteSubnetInput{SubnetId: aws.String(subnetID)}); err != nil {
		t.Fatal(err)
	}

	disassociated, err := client.DisassociateVpcCidrBlock(t.Context(), &ec2.DisassociateVpcCidrBlockInput{
		AssociationId: aws.String(associationID),
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, ignore).Assert(t.Name()+"_disassociate", disassociated)

	after := describeVpcByFilter(t, client, "cidr-block-association.association-id", associationID)
	golden.New(t, ignore).Assert(t.Name()+"_after", after.CidrBlockAssociationSet)

	// The local route of the block goes with it.
	tables, err := client.DescribeRouteTables(t.Context(), &ec2.DescribeRouteTablesInput{
		Filters: []types.Filter{filter("vpc-id", vpcID)},
	})
	if err != nil {
		t.Fatal(err)
	}

	if routes := tables.RouteTables[0].Routes; len(routes) != 1 || aws.ToString(routes[0].DestinationCidrBlock) != "10.170.0.0/16" {
		t.Errorf("routes after disassociation = %+v, want the local route of the VPC alone", routes)
	}

	// The disassociated block is free again, and with it the VPC holds five.
	associate := func(block string) error {
		_, err := client.AssociateVpcCidrBlock(t.Context(), &ec2.AssociateVpcCidrBlockInput{
			VpcId: aws.String(vpcID), CidrBlock: aws.String(block),
		})

		return err
	}

	if err := associate("10.171.0.0/16"); err != nil {
		t.Fatal(err)
	}

	golden.New(t).Assert(t.Name()+"_overlap", asEC2APIError(t, associate("10.171.1.0/24")).Code)

	for _, block := range []string{"10.172.0.0/16", "10.173.0.0/16", "10.174.0.0/16"} {
		if err := associate(block); err != nil {
			t.Fatalf("associate %s: %v", block, err)
		}
	}

	golden.New(t).Assert(t.Name()+"_quota", asEC2APIError(t, associate("10.175.0.0/16")).Code)

	tables, err = client.DescribeRouteTables(t.Context(), &ec2.DescribeRouteTablesInput{
		Filters: []types.Filter{filter("vpc-id", vpcID)},
	})
	if err != nil {
		t.Fatal(err)
	}

	if got := len(tables.RouteTables[0].Routes); got != 5 {
		t.Errorf("local routes = %d, want one for each of the five blocks", got)
	}
}

// describeVpcByFilter returns the one VPC the filter names.
func describeVpcByFilter(t *testing.T, client *ec2.Client, name, value string) types.Vpc {
	t.Helper()

	out, err := client.DescribeVpcs(t.Context(), &ec2.DescribeVpcsInput{
		Filters: []types.Filter{{Name: aws.String(name), Values: []string{value}}},
	})
	if err != nil {
		t.Fatal(err)
	}

	if len(out.Vpcs) != 1 {
		t.Fatalf("DescribeVpcs with %s=%s returned %d VPCs, want 1", name, value, len(out.Vpcs))
	}

	return out.Vpcs[0]
}
