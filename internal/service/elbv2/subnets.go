package elbv2

import "context"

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

// placeSubnets fills in the VPC and the zones of the subnets that are known.
// Subnets that are not known are accepted as they are.
func (s *Service) placeSubnets(ctx context.Context, req *CreateLoadBalancerRequest) {
	if s.subnets == nil {
		return
	}

	req.Zones = map[string]string{}

	for _, id := range req.Subnets {
		vpcID, zone, found := s.subnets.ResolveSubnet(ctx, id)
		if !found {
			continue
		}

		req.Zones[id] = zone

		if req.VpcID == "" {
			req.VpcID = vpcID
		}
	}
}
