//go:build integration

package integration

import (
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/route53resolver"
	"github.com/aws/aws-sdk-go-v2/service/route53resolver/types"
	"github.com/sivchari/golden"
)

// Addresses are added to and removed from an endpoint one at a time.
func TestRoute53Resolver_EndpointIpAddresses(t *testing.T) {
	client := newRoute53ResolverClient(t)
	ctx := t.Context()

	create := func(endpointType types.ResolverEndpointType, addresses []types.IpAddressRequest) *string {
		return createResolverEndpoint(t, client, &route53resolver.CreateResolverEndpointInput{
			CreatorRequestId:     aws.String(uniqueName("resolver-addresses")),
			SecurityGroupIds:     []string{"sg-1"},
			Direction:            types.ResolverEndpointDirectionOutbound,
			ResolverEndpointType: endpointType,
			IpAddresses:          addresses,
		}).ResolverEndpoint.Id
	}
	subnet := func(id string) types.IpAddressRequest { return types.IpAddressRequest{SubnetId: aws.String(id)} }
	endpoint := create(types.ResolverEndpointTypeIpv4, []types.IpAddressRequest{subnet("subnet-a"), subnet("subnet-b")})

	associate := func(id *string, address types.IpAddressUpdate) (*types.ResolverEndpoint, error) {
		out, err := client.AssociateResolverEndpointIpAddress(ctx, &route53resolver.AssociateResolverEndpointIpAddressInput{
			ResolverEndpointId: id, IpAddress: &address,
		})
		if err != nil {
			return nil, err
		}

		return out.ResolverEndpoint, nil
	}
	disassociate := func(id *string, address types.IpAddressUpdate) (*types.ResolverEndpoint, error) {
		out, err := client.DisassociateResolverEndpointIpAddress(ctx, &route53resolver.DisassociateResolverEndpointIpAddressInput{
			ResolverEndpointId: id, IpAddress: &address,
		})
		if err != nil {
			return nil, err
		}

		return out.ResolverEndpoint, nil
	}
	count := func(endpoint *types.ResolverEndpoint, err error) int32 {
		if err != nil {
			t.Fatal(err)
		}

		return aws.ToInt32(endpoint.IpAddressCount)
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
	idOf := func(ip string) *string {
		for _, address := range addresses(endpoint) {
			if aws.ToString(address.Ip) == ip {
				return address.IpId
			}
		}

		t.Fatalf("no address %s", ip)

		return nil
	}

	subnetC := types.IpAddressUpdate{SubnetId: aws.String("subnet-c")}
	chosen := types.IpAddressUpdate{SubnetId: aws.String("subnet-c"), Ip: aws.String("10.0.9.9")}
	counts := []int32{count(associate(endpoint, subnetC)), count(associate(endpoint, chosen))}
	added := addresses(endpoint)

	refusals := map[string]any{}
	refuse := func(name string, _ *types.ResolverEndpoint, err error) {
		if err == nil {
			t.Errorf("%s: accepted", name)

			return
		}

		refusals[name] = route53RefusalOf(t, err)
	}
	refused := func(name string, call func(*string, types.IpAddressUpdate) (*types.ResolverEndpoint, error), id *string, address types.IpAddressUpdate) {
		out, err := call(id, address)
		refuse(name, out, err)
	}

	refused("taken", associate, endpoint, chosen)
	refused("nothing_to_add", associate, endpoint, types.IpAddressUpdate{})
	refused("nothing_to_remove", disassociate, endpoint, types.IpAddressUpdate{})
	refused("two_in_subnet", disassociate, endpoint, subnetC)
	refused("other_subnet", disassociate, endpoint, types.IpAddressUpdate{IpId: idOf("10.0.0.1"), SubnetId: aws.String("subnet-b")})
	refused("unknown_endpoint", associate, aws.String("rslvr-out-unknown"), subnetC)

	// Terraform names an address by its ID, subnet and IP at once.
	counts = append(counts,
		count(disassociate(endpoint, types.IpAddressUpdate{
			IpId: idOf("10.0.2.3"), SubnetId: aws.String("subnet-c"), Ip: aws.String("10.0.2.3"),
		})),
		count(disassociate(endpoint, chosen)),
	)

	refused("below_two", disassociate, endpoint, types.IpAddressUpdate{IpId: idOf("10.0.0.1")})

	full := create(types.ResolverEndpointTypeIpv4, resolverSubnets(20))
	refused("too_many", associate, full, subnetC)

	dualstack := create(types.ResolverEndpointTypeDualstack, resolverSubnets(2))
	count(associate(dualstack, subnetC))

	ipv6 := create(types.ResolverEndpointTypeIpv6, resolverSubnets(2))

	golden.New(t, golden.WithIgnoreFields("ResultMetadata", "IpId", "CreationTime", "ModificationTime")).
		Assert(t.Name(), map[string]any{
			"counts":    counts,
			"added":     added,
			"left":      addresses(endpoint),
			"dualstack": addresses(dualstack),
			"ipv6":      addresses(ipv6),
			"refusals":  refusals,
		})
}
