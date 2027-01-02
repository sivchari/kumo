package elbv2

import (
	"cmp"
	"context"
	"fmt"
)

// SubnetResolver looks subnets up where they are kept.
type SubnetResolver interface {
	// ResolveSubnet returns the VPC and the availability zone of a subnet, and
	// false for one it does not know.
	ResolveSubnet(ctx context.Context, id string) (vpcID, zone string, found bool)
}

// SetSubnetResolver sets where the subnets of a load balancer are looked up.
func (s *Service) SetSubnetResolver(resolver SubnetResolver) {
	s.subnets = resolver
}

// placeSubnets returns the VPC and, by subnet ID, the zones of the subnets that
// are known. Subnets that are not known are accepted as they are.
func (s *Service) placeSubnets(ctx context.Context, ids []string) (string, map[string]string) {
	if s.subnets == nil {
		return "", nil
	}

	var vpcID string

	zones := map[string]string{}

	for _, id := range ids {
		vpc, zone, found := s.subnets.ResolveSubnet(ctx, id)
		if !found {
			continue
		}

		zones[id] = zone
		vpcID = cmp.Or(vpcID, vpc)
	}

	return vpcID, zones
}

// zonesFor returns the zones of a load balancer in the subnets. A subnet that
// zones does not name gets a zone of the region by its position.
func zonesFor(region string, subnets []string, zones map[string]string, mappings []SubnetMapping) []AvailabilityZone {
	out := make([]AvailabilityZone, 0, len(subnets))

	for i, subnet := range subnets {
		zone := AvailabilityZone{
			ZoneName: cmp.Or(zones[subnet], fmt.Sprintf("%s%c", region, 'a'+byte(i%3))),
			SubnetID: subnet,
		}
		zone.applyMapping(mappings)
		out = append(out, zone)
	}

	return out
}
