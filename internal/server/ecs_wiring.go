package server

import (
	"context"

	"github.com/sivchari/kumo/internal/service"
	"github.com/sivchari/kumo/internal/service/ec2"
	"github.com/sivchari/kumo/internal/service/ecs"
)

// wireECS lets the tasks of ECS services take their addresses from the subnets
// that EC2 holds, and registers them with the target groups of Elastic Load
// Balancing.
func wireECS(registry *service.Registry) {
	tasks, ok := lookupService[*ecs.Service](registry, "ecs")
	if !ok {
		return
	}

	if ec2Svc, ok := lookupService[*ec2.Service](registry, "ec2"); ok {
		tasks.SetNetwork(&ecsNetwork{storage: ec2Svc.Storage()})
	}

	// Matched by its methods rather than its type, as for Auto Scaling.
	if elbSvc, ok := registry.Get("elasticloadbalancingv2"); ok {
		if targets, ok := elbSvc.(ecs.LoadBalancing); ok {
			tasks.SetLoadBalancing(targets)
		}
	}
}

// ecsNetwork adapts the EC2 storage to ecs.Network.
type ecsNetwork struct {
	storage ec2.Storage
}

// SubnetBlocks returns the IPv4 block of each subnet that exists.
func (n *ecsNetwork) SubnetBlocks(ctx context.Context, ids []string) map[string]string {
	blocks := make(map[string]string, len(ids))

	for _, id := range ids {
		// The only failure of the in-memory lookup is an unknown ID.
		subnets, err := n.storage.DescribeSubnets(ctx, []string{id})
		if err == nil && len(subnets) == 1 {
			blocks[id] = subnets[0].CidrBlock
		}
	}

	return blocks
}
