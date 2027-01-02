package server

import (
	"context"

	"github.com/sivchari/kumo/internal/service"
	"github.com/sivchari/kumo/internal/service/ec2"
	"github.com/sivchari/kumo/internal/service/elbv2"
)

// wireELBv2toEC2 lets a load balancer take its VPC and zones from the subnets
// that EC2 holds.
func wireELBv2toEC2(registry *service.Registry) {
	elbSvc, ok := lookupService[*elbv2.Service](registry, "elasticloadbalancingv2")
	if !ok {
		return
	}

	ec2Svc, ok := lookupService[*ec2.Service](registry, "ec2")
	if !ok {
		return
	}

	elbSvc.SetSubnetResolver(&elbSubnetResolver{storage: ec2Svc.Storage()})
}

// elbSubnetResolver adapts the EC2 storage layer to the elbv2.SubnetResolver
// interface.
type elbSubnetResolver struct {
	storage ec2.Storage
}

// ResolveSubnet returns the VPC and the availability zone of a subnet.
func (r *elbSubnetResolver) ResolveSubnet(ctx context.Context, id string) (string, string, bool) {
	// The only failure of the in-memory lookup is an unknown ID.
	subnets, err := r.storage.DescribeSubnets(ctx, []string{id})
	if err != nil || len(subnets) != 1 {
		return "", "", false
	}

	return subnets[0].VpcID, subnets[0].AvailabilityZone, true
}
