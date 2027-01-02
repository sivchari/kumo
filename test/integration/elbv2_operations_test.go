//go:build integration

package integration

import (
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2"
	"github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2/types"
	"github.com/sivchari/golden"
)

// elbv2Described returns what DescribeLoadBalancers reports of the load
// balancer that an operation changes.
func elbv2Described(t *testing.T, client *elasticloadbalancingv2.Client, arn *string) types.LoadBalancer {
	t.Helper()

	out, err := client.DescribeLoadBalancers(t.Context(), &elasticloadbalancingv2.DescribeLoadBalancersInput{
		LoadBalancerArns: []string{aws.ToString(arn)},
	})
	if err != nil {
		t.Fatal(err)
	}

	return out.LoadBalancers[0]
}

// SetSecurityGroups replaces the groups of Application and Network Load
// Balancers, but gives none to one that cannot have them.
func TestELBv2_SetSecurityGroups(t *testing.T) {
	client := newELBv2Client(t)
	ctx := t.Context()
	got := map[string]any{}

	for name, input := range map[string]*elasticloadbalancingv2.CreateLoadBalancerInput{
		"application": {SecurityGroups: []string{"sg-one"}},
		"network":     {Type: types.LoadBalancerTypeEnumNetwork, SecurityGroups: []string{"sg-one"}},
		"open":        {Type: types.LoadBalancerTypeEnumNetwork},
		"gateway":     {Type: types.LoadBalancerTypeEnumGateway},
	} {
		input.Name, input.Subnets = aws.String("secured-"+name), []string{"subnet-one"}
		arn := createELBv2LoadBalancer(t, client, input)
		set := &elasticloadbalancingv2.SetSecurityGroupsInput{
			LoadBalancerArn: arn, SecurityGroups: []string{"sg-two", "sg-three"},
		}

		if name == "network" {
			set.EnforceSecurityGroupInboundRulesOnPrivateLinkTraffic = types.EnforceSecurityGroupInboundRulesOnPrivateLinkTrafficEnumOff
		}

		before := elbv2Described(t, client, arn)

		out, err := client.SetSecurityGroups(ctx, set)
		if err != nil {
			got[name] = elbv2CodeOf(t, err)

			continue
		}

		after := elbv2Described(t, client, arn)
		got[name] = map[string]any{
			"before":   []any{before.SecurityGroups, before.EnforceSecurityGroupInboundRulesOnPrivateLinkTraffic},
			"answered": []any{out.SecurityGroupIds, out.EnforceSecurityGroupInboundRulesOnPrivateLinkTraffic},
			"after":    []any{after.SecurityGroups, after.EnforceSecurityGroupInboundRulesOnPrivateLinkTraffic},
		}
	}

	golden.New(t).Assert(t.Name(), got)
}

// SetSubnets replaces the subnets, with their zones and addresses.
func TestELBv2_SetSubnets(t *testing.T) {
	client := newELBv2Client(t)
	ctx := t.Context()
	arn := createELBv2LoadBalancer(t, client, &elasticloadbalancingv2.CreateLoadBalancerInput{
		Name: aws.String("moved"), Type: types.LoadBalancerTypeEnumNetwork, Subnets: []string{"subnet-one"},
	})

	out, err := client.SetSubnets(ctx, &elasticloadbalancingv2.SetSubnetsInput{
		LoadBalancerArn: arn,
		SubnetMappings: []types.SubnetMapping{
			{SubnetId: aws.String("subnet-two"), AllocationId: aws.String("eipalloc-two")},
			{SubnetId: aws.String("subnet-three")},
		},
		IpAddressType: types.IpAddressTypeDualstack,
	})
	if err != nil {
		t.Fatal(err)
	}

	after := elbv2Described(t, client, arn)
	_, none := client.SetSubnets(ctx, &elasticloadbalancingv2.SetSubnetsInput{LoadBalancerArn: arn})

	golden.New(t, golden.WithIgnoreOrder(false)).Assert(t.Name(), elbv2Reported(t, map[string]any{
		"answered": []any{out.AvailabilityZones, out.IpAddressType},
		"after":    []any{after.AvailabilityZones, after.IpAddressType},
		"none":     elbv2CodeOf(t, none),
	}))
}

// SetIpAddressType changes the address type where the load balancer can have it.
func TestELBv2_SetIpAddressType(t *testing.T) {
	client := newELBv2Client(t)
	ctx := t.Context()
	public := createELBv2LoadBalancer(t, client, &elasticloadbalancingv2.CreateLoadBalancerInput{
		Name: aws.String("addressed-public"), Subnets: []string{"subnet-one"},
	})
	network := createELBv2LoadBalancer(t, client, &elasticloadbalancingv2.CreateLoadBalancerInput{
		Name: aws.String("addressed-network"), Type: types.LoadBalancerTypeEnumNetwork, Subnets: []string{"subnet-one"},
	})
	internal := createELBv2LoadBalancer(t, client, &elasticloadbalancingv2.CreateLoadBalancerInput{
		Name: aws.String("addressed-inside"), Subnets: []string{"subnet-one"}, Scheme: types.LoadBalancerSchemeEnumInternal,
	})
	got := []any{}

	for _, change := range []struct {
		arn  *string
		kind types.IpAddressType
	}{
		{public, types.IpAddressTypeDualstackWithoutPublicIpv4},
		{network, types.IpAddressTypeDualstack},
		{network, types.IpAddressTypeDualstackWithoutPublicIpv4},
		{internal, types.IpAddressTypeDualstack},
		{public, "ipv9"},
	} {
		_, err := client.SetIpAddressType(ctx, &elasticloadbalancingv2.SetIpAddressTypeInput{
			LoadBalancerArn: change.arn, IpAddressType: change.kind,
		})
		outcome := "changed"

		if err != nil {
			outcome = elbv2CodeOf(t, err)
		}

		got = append(got, []any{change.kind, outcome, elbv2Described(t, client, change.arn).IpAddressType})
	}

	golden.New(t, golden.WithIgnoreOrder(false)).Assert(t.Name(), got)
}
