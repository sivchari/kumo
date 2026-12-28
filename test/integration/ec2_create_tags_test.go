//go:build integration

package integration

import (
	"context"
	"slices"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	"github.com/aws/aws-sdk-go-v2/service/ec2/types"
	"github.com/sivchari/golden"
)

// The tags given to a create call are reported by it and found by a
// description.

func TestEC2_CreateNatGateway_TagSpecifications(t *testing.T) {
	client := newEC2Client(t)
	d := newDescribeRun(t)
	vpcID := d.createVpc(t, "vpc", "dev", "10.102.0.0/16")
	subnetID := d.createSubnet(t, "subnet", "dev", vpcID, "10.102.1.0/24", "us-east-1a")

	created, err := client.CreateNatGateway(t.Context(), &ec2.CreateNatGatewayInput{
		SubnetId:         aws.String(subnetID),
		ConnectivityType: types.ConnectivityTypePrivate,
		TagSpecifications: []types.TagSpecification{{
			ResourceType: types.ResourceTypeNatgateway,
			Tags:         nameAndEnv("tagged-nat", "dev"),
		}},
	})
	if err != nil {
		t.Fatal(err)
	}

	id := created.NatGateway.NatGatewayId

	t.Cleanup(func() {
		_, _ = client.DeleteNatGateway(context.Background(), &ec2.DeleteNatGatewayInput{NatGatewayId: id})
	})

	ignore := golden.WithIgnoreFields("NatGatewayId", "NetworkInterfaceId", "SubnetId", "VpcId", "NextToken", "ResultMetadata")
	golden.New(t, ignore).Assert(t.Name()+"_create", created)

	// The subnet keeps out gateways of the same name left by other runs.
	found, err := client.DescribeNatGateways(t.Context(), &ec2.DescribeNatGatewaysInput{
		Filter: []types.Filter{filter("tag:Name", "tagged-nat"), filter("subnet-id", subnetID)},
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, ignore).Assert(t.Name()+"_find", found)
}

func TestEC2_CreateKeyPair_TagSpecifications(t *testing.T) {
	client := newEC2Client(t)
	d := newDescribeRun(t)
	name := d.id + "-created"

	created, err := client.CreateKeyPair(t.Context(), &ec2.CreateKeyPairInput{
		KeyName:           aws.String(name),
		TagSpecifications: d.tags(types.ResourceTypeKeyPair, "tagged-key", "dev"),
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteKeyPair(context.Background(), &ec2.DeleteKeyPairInput{KeyPairId: created.KeyPairId})
	})

	found, err := client.DescribeKeyPairs(t.Context(), &ec2.DescribeKeyPairsInput{
		Filters: []types.Filter{d.scope()},
	})
	if err != nil {
		t.Fatal(err)
	}

	if len(found.KeyPairs) != 1 || aws.ToString(found.KeyPairs[0].KeyPairId) != aws.ToString(created.KeyPairId) {
		t.Fatalf("found %d key pairs, want the created one", len(found.KeyPairs))
	}

	// The run tag differs between runs, so only the other tags are compared.
	golden.New(t).Assert(t.Name()+"_tags", map[string][]string{
		"CreateKeyPair":    stableTags(created.Tags),
		"DescribeKeyPairs": stableTags(found.KeyPairs[0].Tags),
	})
}

// stableTags returns "key=value" for every tag but the run tag, sorted.
func stableTags(tags []types.Tag) []string {
	out := make([]string, 0, len(tags))

	for _, tag := range tags {
		if aws.ToString(tag.Key) != describeRunTag {
			out = append(out, aws.ToString(tag.Key)+"="+aws.ToString(tag.Value))
		}
	}

	slices.Sort(out)

	return out
}
