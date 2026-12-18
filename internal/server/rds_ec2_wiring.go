package server

import (
	"context"
	"errors"
	"fmt"

	"github.com/sivchari/kumo/internal/service"
	"github.com/sivchari/kumo/internal/service/ec2"
	"github.com/sivchari/kumo/internal/service/rds"
)

// wireRDStoEC2 lets RDS validate DB subnet group subnets against the subnets
// that EC2 holds.
func wireRDStoEC2(registry *service.Registry) {
	rdsSvc, ok := registry.Get("rds")
	if !ok {
		return
	}

	ec2Svc, ok := registry.Get("ec2")
	if !ok {
		return
	}

	rdsTyped, ok := rdsSvc.(*rds.Service)
	if !ok {
		return
	}

	ec2Typed, ok := ec2Svc.(*ec2.Service)
	if !ok {
		return
	}

	rdsTyped.SetSubnetResolver(&ec2SubnetResolver{storage: ec2Typed.Storage()})
}

// ec2SubnetResolver adapts the EC2 storage layer to the rds.SubnetResolver
// interface.
type ec2SubnetResolver struct {
	storage ec2.Storage
}

// ResolveSubnets returns the EC2 subnets for ids in the same order.
func (r *ec2SubnetResolver) ResolveSubnets(ctx context.Context, ids []string) ([]rds.SubnetInfo, error) {
	infos := make([]rds.SubnetInfo, 0, len(ids))

	for _, id := range ids {
		// One ID per call: EC2 fails the whole lookup on the first unknown ID
		// without saying which others are missing.
		subnets, err := r.storage.DescribeSubnets(ctx, []string{id}, nil)
		if err != nil {
			var ec2Err *ec2.Error
			if errors.As(err, &ec2Err) {
				return nil, &rds.SubnetNotFoundError{ID: id}
			}

			return nil, fmt.Errorf("failed to describe subnet %s: %w", id, err)
		}

		if len(subnets) != 1 {
			return nil, &rds.SubnetNotFoundError{ID: id}
		}

		infos = append(infos, rds.SubnetInfo{
			ID:               subnets[0].SubnetID,
			VpcID:            subnets[0].VpcID,
			AvailabilityZone: subnets[0].AvailabilityZone,
		})
	}

	return infos, nil
}
