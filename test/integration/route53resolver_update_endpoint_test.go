//go:build integration

package integration

import (
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/route53resolver"
	"github.com/aws/aws-sdk-go-v2/service/route53resolver/types"
	"github.com/sivchari/golden"
)

// An endpoint takes new settings and keeps the ones an update leaves out.
func TestRoute53Resolver_UpdateResolverEndpoint(t *testing.T) {
	client := newRoute53ResolverClient(t)
	ctx := t.Context()

	create := func(direction types.ResolverEndpointDirection, change func(*route53resolver.CreateResolverEndpointInput)) *types.ResolverEndpoint {
		input := &route53resolver.CreateResolverEndpointInput{
			CreatorRequestId: aws.String(uniqueName("resolver-update-endpoint")),
			Name:             aws.String("before"),
			SecurityGroupIds: []string{"sg-1"},
			Direction:        direction,
			IpAddresses:      resolverSubnets(2),
		}
		change(input)

		return createResolverEndpoint(t, client, input).ResolverEndpoint
	}
	asIs := func(*route53resolver.CreateResolverEndpointInput) {}

	outbound := create(types.ResolverEndpointDirectionOutbound, asIs).Id
	inbound := create(types.ResolverEndpointDirectionInbound, func(in *route53resolver.CreateResolverEndpointInput) {
		in.Dns64Enabled = aws.Bool(true)
		in.RniEnhancedMetricsEnabled = aws.Bool(true)
	})
	delegation := create(types.ResolverEndpointDirectionInboundDelegation, asIs).Id

	update := func(input route53resolver.UpdateResolverEndpointInput) (*types.ResolverEndpoint, error) {
		out, err := client.UpdateResolverEndpoint(ctx, &input)
		if err != nil {
			return nil, err
		}

		return out.ResolverEndpoint, nil
	}
	mustUpdate := func(input route53resolver.UpdateResolverEndpointInput) *types.ResolverEndpoint {
		endpoint, err := update(input)
		if err != nil {
			t.Fatal(err)
		}

		return endpoint
	}
	addresses := func(id *string) []types.IpAddressResponse {
		out, err := client.ListResolverEndpointIpAddresses(ctx, &route53resolver.ListResolverEndpointIpAddressesInput{
			ResolverEndpointId: id,
		})
		if err != nil {
			t.Fatal(err)
		}

		return out.IpAddresses
	}

	// The addresses are listed in the order of their random IDs.
	var first *string

	for _, address := range addresses(outbound) {
		if aws.ToString(address.Ip) == "10.0.0.1" {
			first = address.IpId
		}
	}

	updated := mustUpdate(route53resolver.UpdateResolverEndpointInput{
		ResolverEndpointId:             outbound,
		Name:                           aws.String("after"),
		ResolverEndpointType:           types.ResolverEndpointTypeDualstack,
		Protocols:                      []types.Protocol{types.ProtocolDo53, types.ProtocolDoh},
		Ipv6InternetAccessEnabled:      aws.Bool(true),
		RniEnhancedMetricsEnabled:      aws.Bool(true),
		TargetNameServerMetricsEnabled: aws.Bool(true),
		UpdateIpAddresses:              []types.UpdateIpAddress{{IpId: first, Ipv6: aws.String("2001:db8::99")}},
	})
	dualstack := addresses(outbound)
	renamed := mustUpdate(route53resolver.UpdateResolverEndpointInput{ResolverEndpointId: outbound, Name: aws.String("renamed")})

	// An inbound endpoint moves from Do53 to DoH through both of them.
	refusals := map[string]any{}
	refuse := func(name string, input route53resolver.UpdateResolverEndpointInput) {
		_, err := update(input)
		if err == nil {
			t.Errorf("%s: accepted", name)

			return
		}

		refusals[name] = route53RefusalOf(t, err)
	}
	doh := []types.Protocol{types.ProtocolDoh}

	refuse("do53_to_doh", route53resolver.UpdateResolverEndpointInput{ResolverEndpointId: inbound.Id, Protocols: doh})
	mustUpdate(route53resolver.UpdateResolverEndpointInput{
		ResolverEndpointId: inbound.Id, Protocols: []types.Protocol{types.ProtocolDo53, types.ProtocolDoh},
	})
	moved := mustUpdate(route53resolver.UpdateResolverEndpointInput{
		ResolverEndpointId: inbound.Id, Protocols: doh, Dns64Enabled: aws.Bool(false),
	})

	refuse("delegation_doh", route53resolver.UpdateResolverEndpointInput{ResolverEndpointId: delegation, Protocols: doh})
	refuse("outbound_fips", route53resolver.UpdateResolverEndpointInput{
		ResolverEndpointId: outbound, Protocols: []types.Protocol{types.ProtocolDohfips},
	})
	refuse("no_protocols", route53resolver.UpdateResolverEndpointInput{ResolverEndpointId: outbound, Protocols: []types.Protocol{}})
	refuse("ipv6_type", route53resolver.UpdateResolverEndpointInput{
		ResolverEndpointId: outbound, Name: aws.String("refused"), ResolverEndpointType: types.ResolverEndpointTypeIpv6,
	})
	refuse("outbound_dns64", route53resolver.UpdateResolverEndpointInput{ResolverEndpointId: outbound, Dns64Enabled: aws.Bool(true)})
	refuse("inbound_ipv6_access", route53resolver.UpdateResolverEndpointInput{
		ResolverEndpointId: inbound.Id, Ipv6InternetAccessEnabled: aws.Bool(true),
	})
	refuse("inbound_target_metrics", route53resolver.UpdateResolverEndpointInput{
		ResolverEndpointId: inbound.Id, TargetNameServerMetricsEnabled: aws.Bool(true),
	})
	refuse("unknown_address", route53resolver.UpdateResolverEndpointInput{
		ResolverEndpointId: outbound,
		UpdateIpAddresses:  []types.UpdateIpAddress{{IpId: aws.String("rslvr-ip-unknown"), Ipv6: aws.String("2001:db8::1")}},
	})
	refuse("ipv4_addresses", route53resolver.UpdateResolverEndpointInput{
		ResolverEndpointId: inbound.Id,
		UpdateIpAddresses:  []types.UpdateIpAddress{{IpId: addresses(inbound.Id)[0].IpId, Ipv6: aws.String("2001:db8::1")}},
	})
	refuse("name", route53resolver.UpdateResolverEndpointInput{ResolverEndpointId: outbound, Name: aws.String("42")})
	refuse("unknown_endpoint", route53resolver.UpdateResolverEndpointInput{ResolverEndpointId: aws.String("rslvr-out-unknown")})

	kept, err := client.GetResolverEndpoint(ctx, &route53resolver.GetResolverEndpointInput{ResolverEndpointId: outbound})
	if err != nil {
		t.Fatal(err)
	}

	reverted := mustUpdate(route53resolver.UpdateResolverEndpointInput{
		ResolverEndpointId:        outbound,
		Name:                      aws.String(""),
		ResolverEndpointType:      types.ResolverEndpointTypeIpv4,
		RniEnhancedMetricsEnabled: aws.Bool(false),
	})

	golden.New(t, golden.WithIgnoreFields("ResultMetadata", "Id", "Arn", "CreationTime", "ModificationTime",
		"HostVPCId", "CreatorRequestId", "IpId")).Assert(t.Name(), map[string]any{
		"created":            inbound,
		"updated":            updated,
		"dualstack":          dualstack,
		"renamed":            renamed,
		"moved_to_doh":       moved,
		"kept":               kept.ResolverEndpoint,
		"reverted":           reverted,
		"reverted_addresses": addresses(outbound),
		"refusals":           refusals,
	})
}
