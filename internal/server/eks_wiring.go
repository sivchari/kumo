package server

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"github.com/sivchari/kumo/internal/service"
	"github.com/sivchari/kumo/internal/service/autoscaling"
	"github.com/sivchari/kumo/internal/service/ec2"
	"github.com/sivchari/kumo/internal/service/eks"
)

// AMIs of the EC2 catalog that stand in for the EKS optimized ones.
const (
	eksNodeImageX86 = "ami-0a1b2c3d4e5f60001"
	eksNodeImageARM = "ami-0a1b2c3d4e5f60002"
)

// EC2 error codes of a resource that is already gone.
const (
	ec2SecurityGroupNotFound  = "InvalidGroup.NotFound"
	ec2LaunchTemplateNotFound = "InvalidLaunchTemplateName.NotFoundException"
)

// eksTagOwned marks a resource as belonging to its Kubernetes cluster alone.
const eksTagOwned = "owned"

// wireEKS connects EKS to the network of EC2, and to Auto Scaling for the
// instances of node groups.
func wireEKS(registry *service.Registry) {
	cluster, ok := lookupService[*eks.Service](registry, "eks")
	if !ok {
		return
	}

	ec2Svc, ok := lookupService[*ec2.Service](registry, "ec2")
	if !ok {
		return
	}

	cluster.SetNetwork(&eksNetwork{storage: ec2Svc.Storage()})

	if scaling, ok := lookupService[*autoscaling.Service](registry, "autoscaling"); ok {
		cluster.SetCompute(&eksCompute{storage: ec2Svc.Storage(), scaling: scaling})
	}
}

// eksError turns a refusal of EC2 or Auto Scaling into one of EKS.
func eksError(err error) error {
	var ec2Err *ec2.Error
	if errors.As(err, &ec2Err) {
		return fmt.Errorf("ec2: %w", eks.InvalidParameter(ec2Err.Message))
	}

	var scalingErr *autoscaling.Error
	if errors.As(err, &scalingErr) {
		return fmt.Errorf("autoscaling: %w", eks.InvalidParameter(scalingErr.Message))
	}

	return err
}

// goneIn reports whether err says EC2 has no such resource.
func goneIn(err error, code string) bool {
	var ec2Err *ec2.Error

	return errors.As(err, &ec2Err) && ec2Err.Code == code
}

// eksNetwork adapts the EC2 storage to eks.Network.
type eksNetwork struct {
	storage ec2.Storage
}

// Subnets returns the EC2 subnets of the IDs.
func (n *eksNetwork) Subnets(ctx context.Context, ids []string) ([]eks.Subnet, error) {
	found, err := n.storage.DescribeSubnets(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("failed to describe subnets: %w", eksError(err))
	}

	subnets := make([]eks.Subnet, len(found))
	for i, subnet := range found {
		subnets[i] = eks.Subnet{ID: subnet.SubnetID, VpcID: subnet.VpcID, AvailabilityZone: subnet.AvailabilityZone}
	}

	return subnets, nil
}

// SecurityGroupVPC returns the VPC of the security group.
func (n *eksNetwork) SecurityGroupVPC(ctx context.Context, id string) (string, error) {
	groups, err := n.storage.DescribeSecurityGroups(ctx, []string{id}, nil)
	if err != nil {
		return "", fmt.Errorf("failed to describe %s: %w", id, eksError(err))
	}

	return groups[0].VpcID, nil
}

// CreateClusterSecurityGroup creates the group EKS gives a cluster, whose
// members reach each other.
func (n *eksNetwork) CreateClusterSecurityGroup(ctx context.Context, cluster, vpcID string) (string, error) {
	// The name ends in a part that tells clusters of one name apart over time.
	name := "eks-cluster-sg-" + cluster + "-" + strconv.FormatUint(uint64(uuid.New().ID()), 10)

	group, err := n.storage.CreateSecurityGroup(ctx, &ec2.CreateSecurityGroupRequest{
		GroupName:        name,
		GroupDescription: "EKS created security group for the cluster " + cluster,
		VpcID:            vpcID,
	})
	if err != nil {
		return "", fmt.Errorf("failed to create %s: %w", name, eksError(err))
	}

	self := []ec2.IPPermission{{
		IPProtocol:       "-1",
		FromPort:         -1,
		ToPort:           -1,
		UserIDGroupPairs: []ec2.UserIDGroupPair{{GroupID: group.GroupID}},
	}}
	if err := n.storage.AuthorizeSecurityGroupIngress(ctx, group.GroupID, "", self); err != nil {
		return "", fmt.Errorf("failed to open %s to its members: %w", name, err)
	}

	tags := []ec2.Tag{
		{Key: "Name", Value: name},
		{Key: "aws:eks:cluster-name", Value: cluster},
		{Key: "kubernetes.io/cluster/" + cluster, Value: eksTagOwned},
	}
	if err := n.storage.CreateTags(ctx, []string{group.GroupID}, tags); err != nil {
		return "", fmt.Errorf("failed to tag %s: %w", name, err)
	}

	return group.GroupID, nil
}

// DeleteSecurityGroup deletes the group unless it is already gone.
func (n *eksNetwork) DeleteSecurityGroup(ctx context.Context, id string) error {
	if err := n.storage.DeleteSecurityGroup(ctx, id, ""); err != nil && !goneIn(err, ec2SecurityGroupNotFound) {
		return fmt.Errorf("failed to delete %s: %w", id, err)
	}

	return nil
}

// eksCompute adapts the EC2 storage and Auto Scaling to eks.Compute.
type eksCompute struct {
	storage ec2.Storage
	scaling *autoscaling.Service
}

// LaunchTemplate reads the version of a launch template the specification
// names.
func (c *eksCompute) LaunchTemplate(ctx context.Context, spec *eks.LaunchTemplate) (*eks.Template, error) {
	resolved, err := c.storage.ResolveLaunchTemplate(ctx, ec2.LaunchTemplateRef{ID: spec.ID, Name: spec.Name, Version: spec.Version})
	if err != nil {
		return nil, fmt.Errorf("failed to resolve the launch template: %w", eksError(err))
	}

	return &eks.Template{
		ID:           resolved.ID,
		Name:         resolved.Name,
		Version:      strconv.FormatInt(resolved.Version, 10),
		ImageID:      resolved.Data.Get("ImageId"),
		InstanceType: resolved.Data.Get("InstanceType"),
	}, nil
}

// nodeTemplate returns the data of the launch template of the nodes: that of
// the caller, completed with what EKS chooses.
func (c *eksCompute) nodeTemplate(ctx context.Context, nodes *eks.Nodes) (url.Values, error) {
	data := url.Values{}

	if spec := nodes.LaunchTemplate; spec != nil {
		resolved, err := c.storage.ResolveLaunchTemplate(ctx, ec2.LaunchTemplateRef{ID: spec.ID, Version: spec.Version})
		if err != nil {
			return nil, fmt.Errorf("failed to resolve the launch template: %w", eksError(err))
		}

		for key, values := range resolved.Data {
			data[key] = values
		}
	}

	if data.Get("ImageId") == "" {
		image := eksNodeImageX86
		if strings.Contains(nodes.AmiType, "ARM") {
			image = eksNodeImageARM
		}

		data.Set("ImageId", image)
	}

	if data.Get("InstanceType") == "" {
		data.Set("InstanceType", nodes.InstanceType)
	}

	if nodes.Spot {
		data.Set("InstanceMarketOptions.MarketType", marketSpot)
	}

	if nodes.ClusterSecurityGroupID != "" && !namesSecurityGroups(data) {
		data.Set("SecurityGroupId.1", nodes.ClusterSecurityGroupID)
	}

	return data, nil
}

// namesSecurityGroups reports whether launch template data says which security
// groups instances are in.
func namesSecurityGroups(data url.Values) bool {
	for key := range data {
		name, _, _ := strings.Cut(key, ".")
		if name == "SecurityGroupId" || name == "SecurityGroup" || name == "NetworkInterface" {
			return true
		}
	}

	return false
}

// CreateNodes creates a launch template and an Auto Scaling group named after
// the node group, which launches its instances.
func (c *eksCompute) CreateNodes(ctx context.Context, nodes *eks.Nodes) error {
	data, err := c.nodeTemplate(ctx, nodes)
	if err != nil {
		return err
	}

	template, err := c.storage.CreateLaunchTemplate(ctx, &ec2.NewLaunchTemplate{
		Name: nodes.Group,
		Data: data,
		Tags: []ec2.Tag{
			{Key: "eks:cluster-name", Value: nodes.ClusterName},
			{Key: "eks:nodegroup-name", Value: nodes.NodegroupName},
		},
	})
	if err != nil {
		return fmt.Errorf("failed to create the launch template: %w", eksError(err))
	}

	subnets := strings.Join(nodes.Subnets, ",")

	err = c.scaling.CreateGroup(ctx, &autoscaling.CreateAutoScalingGroupRequest{
		AutoScalingGroupName: nodes.Group,
		GroupSettings: autoscaling.GroupSettings{
			LaunchTemplate:    &autoscaling.LaunchTemplateSpecification{LaunchTemplateID: template.ID, Version: "1"},
			MinSize:           &nodes.MinSize,
			MaxSize:           &nodes.MaxSize,
			DesiredCapacity:   &nodes.DesiredSize,
			VPCZoneIdentifier: &subnets,
		},
		Tags: nodeGroupTags(nodes),
	})
	if err != nil {
		return errors.Join(fmt.Errorf("failed to create the Auto Scaling group: %w", eksError(err)), c.deleteTemplate(ctx, nodes.Group))
	}

	return nil
}

// nodeGroupTags are the tags of the group and its instances, which the Cluster
// Autoscaler discovers groups by.
func nodeGroupTags(nodes *eks.Nodes) []autoscaling.Tag {
	values := [][2]string{
		{"eks:cluster-name", nodes.ClusterName},
		{"eks:nodegroup-name", nodes.NodegroupName},
		{"kubernetes.io/cluster/" + nodes.ClusterName, eksTagOwned},
		{"k8s.io/cluster-autoscaler/enabled", "true"},
		{"k8s.io/cluster-autoscaler/" + nodes.ClusterName, eksTagOwned},
	}

	tags := make([]autoscaling.Tag, len(values))
	for i, tag := range values {
		tags[i] = autoscaling.Tag{Key: tag[0], Value: tag[1], PropagateAtLaunch: true}
	}

	return tags
}

// DeleteNodes deletes the Auto Scaling group and the launch template of a node
// group.
func (c *eksCompute) DeleteNodes(ctx context.Context, group string) error {
	if err := c.scaling.ForceDeleteGroup(ctx, group); err != nil {
		return fmt.Errorf("failed to delete the Auto Scaling group: %w", err)
	}

	return c.deleteTemplate(ctx, group)
}

func (c *eksCompute) deleteTemplate(ctx context.Context, name string) error {
	_, err := c.storage.DeleteLaunchTemplate(ctx, ec2.LaunchTemplateRef{Name: name})
	if err != nil && !goneIn(err, ec2LaunchTemplateNotFound) {
		return fmt.Errorf("failed to delete the launch template: %w", err)
	}

	return nil
}
