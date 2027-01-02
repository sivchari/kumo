//go:build integration

package integration

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2"
	"github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2/types"
	"github.com/sivchari/golden"
)

// The certificate list of a listener holds each certificate once beside the
// default one, which cannot be removed.
func TestELBv2_ListenerCertificates(t *testing.T) {
	client := newELBv2Client(t)
	ctx := t.Context()
	lb := createELBv2LoadBalancer(t, client, &elasticloadbalancingv2.CreateLoadBalancerInput{
		Name: aws.String("certified"), Subnets: []string{"subnet-one"},
	})
	group := createELBv2TargetGroup(t, client, elbv2HTTPGroup("certified"))
	certificate := func(name string) []types.Certificate {
		return []types.Certificate{{CertificateArn: aws.String("arn:aws:acm:us-east-1:000000000000:certificate/" + name)}}
	}
	listen := func(port int32, protocol types.ProtocolEnum, certificates []types.Certificate) *string {
		t.Helper()

		out, err := client.CreateListener(ctx, &elasticloadbalancingv2.CreateListenerInput{
			LoadBalancerArn: lb, Port: aws.Int32(port), Protocol: protocol,
			Certificates: certificates, DefaultActions: elbv2Forward(group),
		})
		if err != nil {
			t.Fatal(err)
		}

		return out.Listeners[0].ListenerArn
	}
	listener := listen(443, types.ProtocolEnumHttps, certificate("default"))
	plain := listen(80, types.ProtocolEnumHttp, nil)
	got := map[string]any{}
	list := func(state string, size *int32) {
		t.Helper()

		var (
			marker *string
			pages  [][]string
		)

		for {
			out, err := client.DescribeListenerCertificates(ctx, &elasticloadbalancingv2.DescribeListenerCertificatesInput{
				ListenerArn: listener, PageSize: size, Marker: marker,
			})
			if err != nil {
				t.Fatal(err)
			}

			page := []string{}
			for _, c := range out.Certificates {
				arn := aws.ToString(c.CertificateArn)
				page = append(page, fmt.Sprintf("%s default=%t", arn[strings.LastIndex(arn, "/")+1:], aws.ToBool(c.IsDefault)))
			}

			pages = append(pages, page)

			if marker = out.NextMarker; marker == nil {
				break
			}
		}

		got[state] = pages
	}
	outcome := func(state string, err error) {
		t.Helper()

		got[state] = "ok"
		if err != nil {
			got[state] = elbv2CodeOf(t, err)
		}
	}
	add := func(state string, to *string, certificates []types.Certificate) {
		t.Helper()

		_, err := client.AddListenerCertificates(ctx, &elasticloadbalancingv2.AddListenerCertificatesInput{
			ListenerArn: to, Certificates: certificates,
		})
		outcome(state, err)
	}
	remove := func(state string, certificates []types.Certificate) {
		t.Helper()

		_, err := client.RemoveListenerCertificates(ctx, &elasticloadbalancingv2.RemoveListenerCertificatesInput{
			ListenerArn: listener, Certificates: certificates,
		})
		outcome(state, err)
	}

	add("1 add", listener, certificate("second"))
	add("2 add again", listener, certificate("second"))
	add("3 add another", listener, certificate("third"))
	add("4 add to HTTP", plain, certificate("second"))
	list("5 list", nil)
	list("6 list by one", aws.Int32(1))
	remove("7 remove the default", certificate("default"))
	remove("8 remove", certificate("second"))
	remove("9 remove again", certificate("second"))

	// The default certificate fills no place in the list.
	for i := range 24 {
		add("10 add up to the quota", listener, certificate(fmt.Sprintf("many-%02d", i)))
	}

	add("11 add over the quota", listener, certificate("one-too-many"))

	golden.New(t, golden.WithIgnoreOrder(false)).Assert(t.Name(), got)
}

// The policies that the aws_lb_ssl_policy data source of Terraform reads.
func TestELBv2_DescribeSSLPolicies(t *testing.T) {
	client := newELBv2Client(t)
	ctx := t.Context()
	got := map[string]any{}

	named, err := client.DescribeSSLPolicies(ctx, &elasticloadbalancingv2.DescribeSSLPoliciesInput{
		Names: []string{"ELBSecurityPolicy-TLS13-1-3-2021-06"},
	})
	if err != nil {
		t.Fatal(err)
	}

	got["named"] = named.SslPolicies

	// The policies of one type, page by page.
	for _, kind := range []types.LoadBalancerTypeEnum{
		types.LoadBalancerTypeEnumApplication, types.LoadBalancerTypeEnumNetwork,
	} {
		var (
			marker *string
			names  []string
		)

		for {
			out, err := client.DescribeSSLPolicies(ctx, &elasticloadbalancingv2.DescribeSSLPoliciesInput{
				LoadBalancerType: kind, PageSize: aws.Int32(20), Marker: marker,
			})
			if err != nil {
				t.Fatal(err)
			}

			for _, p := range out.SslPolicies {
				names = append(names, aws.ToString(p.Name))
			}

			if marker = out.NextMarker; marker == nil {
				break
			}
		}

		got[string(kind)] = map[string]bool{
			"2015-05":          slices.Contains(names, "ELBSecurityPolicy-2015-05"),
			"2016-08":          slices.Contains(names, "ELBSecurityPolicy-2016-08"),
			"more than a page": len(names) > 20,
			"sorted":           slices.IsSorted(names),
		}
	}

	_, err = client.DescribeSSLPolicies(ctx, &elasticloadbalancingv2.DescribeSSLPoliciesInput{
		Names: []string{"ELBSecurityPolicy-none"},
	})
	got["unknown"] = elbv2CodeOf(t, err)

	golden.New(t, golden.WithIgnoreOrder(false)).Assert(t.Name(), got)
}

// The quotas come page by page, as every list of the service does.
func TestELBv2_DescribeAccountLimits(t *testing.T) {
	client := newELBv2Client(t)
	limits := map[string]string{}

	var marker *string

	for {
		out, err := client.DescribeAccountLimits(t.Context(), &elasticloadbalancingv2.DescribeAccountLimitsInput{
			PageSize: aws.Int32(4), Marker: marker,
		})
		if err != nil {
			t.Fatal(err)
		}

		for _, limit := range out.Limits {
			limits[aws.ToString(limit.Name)] = aws.ToString(limit.Max)
		}

		if marker = out.NextMarker; marker == nil {
			break
		}
	}

	golden.New(t).Assert(t.Name(), limits)
}

// The minimum_load_balancer_capacity of Terraform is read back until the
// reservation is provisioned in every zone.
func TestELBv2_CapacityReservation(t *testing.T) {
	client := newELBv2Client(t)
	ctx := t.Context()
	lb := createELBv2LoadBalancer(t, client, &elasticloadbalancingv2.CreateLoadBalancerInput{
		Name: aws.String("reserved"), Subnets: []string{"subnet-one", "subnet-two"},
	})
	got := map[string]any{}
	describe := func(state string) {
		t.Helper()

		out, err := client.DescribeCapacityReservation(ctx, &elasticloadbalancingv2.DescribeCapacityReservationInput{
			LoadBalancerArn: lb,
		})
		if err != nil {
			t.Fatal(err)
		}

		var zones []string
		for _, z := range out.CapacityReservationState {
			zones = append(zones, fmt.Sprintf("%s %s %v",
				aws.ToString(z.AvailabilityZone), z.State.Code, aws.ToFloat64(z.EffectiveCapacityUnits)))
		}

		var units int32
		if out.MinimumLoadBalancerCapacity != nil {
			units = aws.ToInt32(out.MinimumLoadBalancerCapacity.CapacityUnits)
		}

		got[state] = map[string]any{"units": units, "zones": zones, "modified": out.LastModifiedTime != nil}
	}
	modify := func(state string, input elasticloadbalancingv2.ModifyCapacityReservationInput) {
		t.Helper()

		input.LoadBalancerArn = lb

		out, err := client.ModifyCapacityReservation(ctx, &input)
		if err != nil {
			got[state] = elbv2CodeOf(t, err)

			return
		}

		got[state] = fmt.Sprintf("ok, %d zones", len(out.CapacityReservationState))
	}
	reserve := func(units int32) elasticloadbalancingv2.ModifyCapacityReservationInput {
		return elasticloadbalancingv2.ModifyCapacityReservationInput{
			MinimumLoadBalancerCapacity: &types.MinimumLoadBalancerCapacity{CapacityUnits: aws.Int32(units)},
		}
	}

	describe("1 before")
	modify("2 reserve", reserve(101))
	describe("3 reserved")
	modify("4 nothing to change", elasticloadbalancingv2.ModifyCapacityReservationInput{})
	modify("5 no units", reserve(0))
	describe("6 kept")
	modify("7 reset", elasticloadbalancingv2.ModifyCapacityReservationInput{ResetCapacityReservation: aws.Bool(true)})
	describe("8 after")

	golden.New(t, golden.WithIgnoreOrder(false)).Assert(t.Name(), got)
}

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
