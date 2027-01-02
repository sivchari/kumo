//go:build integration

package integration

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/autoscaling"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"
	"github.com/aws/aws-sdk-go-v2/service/eks"
	"github.com/aws/aws-sdk-go-v2/service/eks/types"
	"github.com/sivchari/golden"
)

// eksNode is what the instance of a node is like.
type eksNode struct {
	InstanceType string
	ImageID      string
	Lifecycle    ec2types.InstanceLifecycleType
	State        ec2types.InstanceStateName
}

// eksNodesOf returns the instances of the Auto Scaling group of a node group,
// after checking that they are in its subnets and in the security group.
func eksNodesOf(t *testing.T, nodegroup *types.Nodegroup, securityGroup string) (ids []string, nodes []eksNode) {
	t.Helper()

	name := aws.ToString(nodegroup.Resources.AutoScalingGroups[0].Name)

	groups, err := newAutoScalingClient(t).DescribeAutoScalingGroups(t.Context(), &autoscaling.DescribeAutoScalingGroupsInput{
		AutoScalingGroupNames: []string{name},
	})
	if err != nil {
		t.Fatal(err)
	}

	if len(groups.AutoScalingGroups) != 1 {
		t.Fatalf("Auto Scaling has %d groups named %s", len(groups.AutoScalingGroups), name)
	}

	for _, instance := range groups.AutoScalingGroups[0].Instances {
		ids = append(ids, aws.ToString(instance.InstanceId))
	}

	for _, instance := range eksInstances(t, ids) {
		if !slices.Contains(nodegroup.Subnets, aws.ToString(instance.SubnetId)) {
			t.Errorf("node in subnet %s, not one of %v", aws.ToString(instance.SubnetId), nodegroup.Subnets)
		}

		if !slices.ContainsFunc(instance.SecurityGroups, func(g ec2types.GroupIdentifier) bool { return aws.ToString(g.GroupId) == securityGroup }) {
			t.Errorf("node in security groups %v, want %s", instance.SecurityGroups, securityGroup)
		}

		nodes = append(nodes, eksNode{
			InstanceType: string(instance.InstanceType),
			ImageID:      aws.ToString(instance.ImageId),
			Lifecycle:    instance.InstanceLifecycle,
			State:        instance.State.Name,
		})
	}

	return ids, nodes
}

func eksInstances(t *testing.T, ids []string) []ec2types.Instance {
	t.Helper()

	if len(ids) == 0 {
		return nil
	}

	out, err := newEC2Client(t).DescribeInstances(t.Context(), &ec2.DescribeInstancesInput{InstanceIds: ids})
	if err != nil {
		t.Fatal(err)
	}

	var instances []ec2types.Instance
	for _, reservation := range out.Reservations {
		instances = append(instances, reservation.Instances...)
	}

	return instances
}

// The security group of a cluster and the nodes of its node groups are in EC2
// and Auto Scaling, and go when they are deleted.
func TestEKS_ResourcesInEC2(t *testing.T) {
	client := newEKSClient(t)
	network := newEKSNetwork(t)
	ctx := t.Context()
	name := "eks-resources"
	cluster := createEKSCluster(t, client, network.cluster(name))
	securityGroup := aws.ToString(cluster.ResourcesVpcConfig.ClusterSecurityGroupId)

	group := eksSecurityGroup(t, securityGroup)
	if group == nil {
		t.Fatalf("EC2 has no security group %s", securityGroup)
	}

	if !strings.HasPrefix(aws.ToString(group.GroupName), "eks-cluster-sg-"+name+"-") || aws.ToString(group.VpcId) != network.vpc {
		t.Errorf("security group %s in %s", aws.ToString(group.GroupName), aws.ToString(group.VpcId))
	}

	if len(group.IpPermissions) != 1 || aws.ToString(group.IpPermissions[0].IpProtocol) != "-1" ||
		len(group.IpPermissions[0].UserIdGroupPairs) != 1 ||
		aws.ToString(group.IpPermissions[0].UserIdGroupPairs[0].GroupId) != securityGroup {
		t.Errorf("ingress = %+v, want everything from the group itself", group.IpPermissions)
	}

	tags := map[string]string{}
	for _, tag := range group.Tags {
		tags[aws.ToString(tag.Key)] = aws.ToString(tag.Value)
	}

	if tags["kubernetes.io/cluster/"+name] != "owned" || tags["aws:eks:cluster-name"] != name {
		t.Errorf("tags = %v", tags)
	}

	input := network.nodegroup(name, "workers")
	input.Subnets = network.subnets
	input.ScalingConfig = &types.NodegroupScalingConfig{MinSize: aws.Int32(1), MaxSize: aws.Int32(3), DesiredSize: aws.Int32(2)}
	input.CapacityType = types.CapacityTypesSpot
	input.InstanceTypes = []string{"m5.large"}
	nodegroup := createEKSNodegroup(t, client, input)
	groupName := aws.ToString(nodegroup.Resources.AutoScalingGroups[0].Name)

	ids, nodes := eksNodesOf(t, nodegroup, securityGroup)

	scaling, err := newAutoScalingClient(t).DescribeAutoScalingGroups(ctx, &autoscaling.DescribeAutoScalingGroupsInput{
		AutoScalingGroupNames: []string{groupName},
	})
	if err != nil {
		t.Fatal(err)
	}

	asg := scaling.AutoScalingGroups[0]
	discovery := map[string]string{}
	for _, tag := range asg.Tags {
		discovery[aws.ToString(tag.Key)] = aws.ToString(tag.Value)
	}

	golden.New(t).Assert(t.Name(), map[string]any{
		"sizes": []int32{aws.ToInt32(asg.MinSize), aws.ToInt32(asg.MaxSize), aws.ToInt32(asg.DesiredCapacity)},
		"tags":  discovery,
		"nodes": nodes,
	})

	if _, err := client.DeleteNodegroup(ctx, &eks.DeleteNodegroupInput{ClusterName: aws.String(name), NodegroupName: input.NodegroupName}); err != nil {
		t.Fatal(err)
	}

	checkEKSNodesGone(t, groupName, ids)

	if _, err := client.DeleteCluster(ctx, &eks.DeleteClusterInput{Name: aws.String(name)}); err != nil {
		t.Fatal(err)
	}

	if eksSecurityGroup(t, securityGroup) != nil {
		t.Errorf("security group %s outlived its cluster", securityGroup)
	}
}

// checkEKSNodesGone checks that the Auto Scaling group and the launch template
// of a deleted node group are gone and its instances terminated.
func checkEKSNodesGone(t *testing.T, group string, ids []string) {
	t.Helper()

	groups, err := newAutoScalingClient(t).DescribeAutoScalingGroups(t.Context(), &autoscaling.DescribeAutoScalingGroupsInput{
		AutoScalingGroupNames: []string{group},
	})
	if err != nil {
		t.Fatal(err)
	}

	if len(groups.AutoScalingGroups) != 0 {
		t.Errorf("Auto Scaling group %s outlived its node group", group)
	}

	for _, instance := range eksInstances(t, ids) {
		if instance.State.Name != ec2types.InstanceStateNameTerminated {
			t.Errorf("instance %s is %s", aws.ToString(instance.InstanceId), instance.State.Name)
		}
	}

	templates, err := newEC2Client(t).DescribeLaunchTemplates(t.Context(), &ec2.DescribeLaunchTemplatesInput{
		Filters: []ec2types.Filter{{Name: aws.String("launch-template-name"), Values: []string{group}}},
	})
	if err != nil {
		t.Fatal(err)
	}

	if len(templates.LaunchTemplates) != 0 {
		t.Errorf("launch template %s outlived its node group", group)
	}
}

// createEKSLaunchTemplate creates a launch template for node groups.
func createEKSLaunchTemplate(t *testing.T, name string, data *ec2types.RequestLaunchTemplateData) {
	t.Helper()

	client := newEC2Client(t)

	if _, err := client.CreateLaunchTemplate(t.Context(), &ec2.CreateLaunchTemplateInput{
		LaunchTemplateName: aws.String(name),
		LaunchTemplateData: data,
	}); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteLaunchTemplate(context.Background(), &ec2.DeleteLaunchTemplateInput{LaunchTemplateName: aws.String(name)})
	})
}

// What a launch template describes is not reported by the node group, and its
// nodes are launched from it.
func TestEKS_NodegroupWithLaunchTemplate(t *testing.T) {
	client := newEKSClient(t)
	network := newEKSNetwork(t)
	name := "eks-templated"
	cluster := createEKSCluster(t, client, network.cluster(name))
	securityGroup := aws.ToString(cluster.ResourcesVpcConfig.ClusterSecurityGroupId)

	typed, imaged := uniqueName("typed"), uniqueName("imaged")
	createEKSLaunchTemplate(t, typed, &ec2types.RequestLaunchTemplateData{InstanceType: ec2types.InstanceTypeM6iLarge})
	createEKSLaunchTemplate(t, imaged, &ec2types.RequestLaunchTemplateData{ImageId: aws.String("ami-0123456789abcdef0")})

	got := map[string]any{}

	for nodegroup, template := range map[string]string{"typed": typed, "imaged": imaged} {
		input := network.nodegroup(name, nodegroup)
		input.LaunchTemplate = &types.LaunchTemplateSpecification{Name: aws.String(template)}
		created := createEKSNodegroup(t, client, input)

		described := describeEKSNodegroup(t, client, name, nodegroup)
		reported := described.LaunchTemplate
		if aws.ToString(reported.Name) != template || !strings.HasPrefix(aws.ToString(reported.Id), "lt-") {
			t.Errorf("launch template = %s (%s), want %s", aws.ToString(reported.Name), aws.ToString(reported.Id), template)
		}

		_, nodes := eksNodesOf(t, created, securityGroup)
		got[nodegroup] = map[string]any{
			"templateVersion": reported.Version,
			"amiType":         described.AmiType,
			"releaseVersion":  described.ReleaseVersion,
			"diskSize":        described.DiskSize,
			"instanceTypes":   described.InstanceTypes,
			"nodes":           nodes,
		}
	}

	conflicts := map[string]*eks.CreateNodegroupInput{
		"instance types with a template that names one": network.nodegroup(name, "refused"),
		"AMI type with a template that names an AMI":    network.nodegroup(name, "refused"),
	}
	conflicts["instance types with a template that names one"].LaunchTemplate = &types.LaunchTemplateSpecification{Name: aws.String(typed)}
	conflicts["instance types with a template that names one"].InstanceTypes = []string{"m5.large"}
	conflicts["AMI type with a template that names an AMI"].LaunchTemplate = &types.LaunchTemplateSpecification{Name: aws.String(imaged)}
	conflicts["AMI type with a template that names an AMI"].AmiType = types.AMITypesAl2023X8664Standard

	for conflict, input := range conflicts {
		_, err := client.CreateNodegroup(t.Context(), input)
		got[conflict] = eksRefusalOf(t, err)
	}

	golden.New(t, golden.WithIgnoreOrder(false)).Assert(t.Name(), got)
}
