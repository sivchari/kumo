package eks

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"strconv"

	"github.com/google/uuid"
)

// minSubnets is the number of subnets, in as many availability zones, a cluster
// needs.
const minSubnets = 2

// joinNetwork finds the VPC of a new cluster and creates its security group.
func (s *Service) joinNetwork(ctx context.Context, req *CreateClusterRequest) error {
	if s.network == nil {
		return nil
	}

	vpc := req.ResourcesVpcConfig

	subnets, err := s.network.Subnets(ctx, vpc.SubnetIDs)
	if err != nil {
		return fmt.Errorf("failed to read the subnets: %w", err)
	}

	zones := make(map[string]bool, len(subnets))

	for _, subnet := range subnets {
		if subnet.VpcID != subnets[0].VpcID {
			return invalid("Subnets specified must be in the same VPC")
		}

		zones[subnet.AvailabilityZone] = true
	}

	if len(zones) < minSubnets {
		return invalid("Subnets specified must be in at least two different availability zones")
	}

	req.vpcID = subnets[0].VpcID

	for _, id := range vpc.SecurityGroupIDs {
		groupVPC, err := s.network.SecurityGroupVPC(ctx, id)
		if err != nil {
			return fmt.Errorf("failed to read the security group: %w", err)
		}

		if groupVPC != req.vpcID {
			return invalid("Security group %s is not in VPC %s", id, req.vpcID)
		}
	}

	req.clusterSecurityGroupID, err = s.network.CreateClusterSecurityGroup(ctx, req.Name, req.vpcID)
	if err != nil {
		return fmt.Errorf("failed to create the cluster security group: %w", err)
	}

	return nil
}

// deleteSecurityGroup deletes a cluster security group. A group something else
// still uses stays, and the cluster is deleted all the same.
func (s *Service) deleteSecurityGroup(ctx context.Context, id string) {
	if s.network == nil || id == "" {
		return
	}

	if err := s.network.DeleteSecurityGroup(context.WithoutCancel(ctx), id); err != nil {
		slog.WarnContext(ctx, "eks cluster security group left behind", "group", id, "error", err)
	}
}

// checkNodeNetwork checks the subnets and security groups of a new node group.
func (s *Service) checkNodeNetwork(ctx context.Context, req *CreateNodegroupRequest, cluster *Cluster) error {
	if s.network == nil {
		return nil
	}

	subnets, err := s.network.Subnets(ctx, req.Subnets)
	if err != nil {
		return fmt.Errorf("failed to read the subnets: %w", err)
	}

	// A cluster of an earlier snapshot may name subnets EC2 does not know,
	// which leaves its VPC unknown.
	// EC2 answers with every subnet when asked for none.
	if vpc := cluster.ResourcesVpcConfig; vpc != nil && len(vpc.SubnetIDs) > 0 {
		own, err := s.network.Subnets(ctx, vpc.SubnetIDs)
		if err == nil && slices.ContainsFunc(subnets, func(subnet Subnet) bool { return subnet.VpcID != own[0].VpcID }) {
			return invalid("Subnets of a node group must be in the VPC of the cluster, %s", own[0].VpcID)
		}
	}

	if access := req.RemoteAccess; access != nil {
		for _, id := range access.SourceSecurityGroups {
			if _, err := s.network.SecurityGroupVPC(ctx, id); err != nil {
				return fmt.Errorf("failed to read the security group: %w", err)
			}
		}
	}

	return nil
}

// useLaunchTemplate reads the launch template of a new node group and checks
// the request against it.
func (s *Service) useLaunchTemplate(ctx context.Context, req *CreateNodegroupRequest) error {
	var template Template

	if s.compute != nil && req.LaunchTemplate != nil {
		found, err := s.compute.LaunchTemplate(ctx, req.LaunchTemplate)
		if err != nil {
			return fmt.Errorf("failed to read the launch template: %w", err)
		}

		req.template, template = found, *found
	}

	if template.InstanceType != "" && len(req.InstanceTypes) > 0 {
		return invalid("instanceTypes cannot be specified with a launch template that names an instance type")
	}

	if template.ImageID == "" {
		if req.AmiType == amiTypeCustom && s.compute != nil {
			return invalid("amiType %s takes a launch template that names an AMI", amiTypeCustom)
		}

		return nil
	}

	if (req.AmiType != "" && req.AmiType != amiTypeCustom) || req.ReleaseVersion != "" || req.Version != "" {
		return invalid("amiType, releaseVersion and version cannot be specified with a launch template that names an AMI")
	}

	return nil
}

// newGroupName returns the name of the Auto Scaling group of a node group.
func newGroupName(nodegroup string) string {
	return "eks-" + nodegroup + "-" + uuid.New().String()
}

// createNodes creates the Auto Scaling group the node group names.
func (s *Service) createNodes(ctx context.Context, nodegroup *Nodegroup, cluster *Cluster) error {
	scaling := nodegroup.ScalingConfig

	nodes := &Nodes{
		Group:          nodegroup.Resources.AutoScalingGroups[0].Name,
		ClusterName:    nodegroup.ClusterName,
		NodegroupName:  nodegroup.NodegroupName,
		LaunchTemplate: nodegroup.LaunchTemplate,
		AmiType:        nodegroup.AmiType,
		Spot:           nodegroup.CapacityType == capacitySpot,
		Subnets:        nodegroup.Subnets,
		MinSize:        valueOf(scaling.MinSize),
		MaxSize:        valueOf(scaling.MaxSize),
		DesiredSize:    valueOf(scaling.DesiredSize),
	}

	// A launch template that names an instance type overrides this one.
	nodes.InstanceType = defaultInstanceType
	if len(nodegroup.InstanceTypes) > 0 {
		nodes.InstanceType = nodegroup.InstanceTypes[0]
	}

	if vpc := cluster.ResourcesVpcConfig; vpc != nil {
		nodes.ClusterSecurityGroupID = vpc.ClusterSecurityGroupID
	}

	if err := s.compute.CreateNodes(ctx, nodes); err != nil {
		return fmt.Errorf("failed to create the nodes of %s: %w", strconv.Quote(nodegroup.NodegroupName), err)
	}

	return nil
}

// deleteNodes deletes the Auto Scaling group of a node group.
func (s *Service) deleteNodes(ctx context.Context, nodegroup *Nodegroup) {
	if s.compute == nil || nodegroup.Resources == nil {
		return
	}

	for _, group := range nodegroup.Resources.AutoScalingGroups {
		if err := s.compute.DeleteNodes(context.WithoutCancel(ctx), group.Name); err != nil {
			slog.WarnContext(ctx, "eks node group instances left behind", "group", group.Name, "error", err)
		}
	}
}

func valueOf(n *int) int {
	if n == nil {
		return 0
	}

	return *n
}
