//go:build integration

package integration

import (
	"context"
	"encoding/base64"
	"errors"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	awshttp "github.com/aws/aws-sdk-go-v2/aws/transport/http"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"
	"github.com/aws/aws-sdk-go-v2/service/eks"
	"github.com/aws/aws-sdk-go-v2/service/eks/types"
	"github.com/aws/smithy-go"
	"github.com/sivchari/golden"
)

const (
	eksClusterRole = "arn:aws:iam::123456789012:role/eks-cluster-role"
	eksNodeRole    = "arn:aws:iam::123456789012:role/eks-node-role"
)

func newEKSClient(t *testing.T) *eks.Client {
	t.Helper()

	return eks.NewFromConfig(awsConfig(t), func(o *eks.Options) {
		o.BaseEndpoint = aws.String(testEndpoint())
	})
}

// eksNetwork is what EKS needs of EC2: a VPC with subnets in two availability
// zones.
type eksNetwork struct {
	vpc     string
	subnets []string
}

// newEKSNetwork creates a network and, when the test ends, deletes it, which
// fails if EKS left anything in it.
func newEKSNetwork(t *testing.T) eksNetwork {
	t.Helper()

	client := newEC2Client(t)

	vpc, err := client.CreateVpc(t.Context(), &ec2.CreateVpcInput{CidrBlock: aws.String("10.0.0.0/16")})
	if err != nil {
		t.Fatalf("failed to create VPC: %v", err)
	}

	network := eksNetwork{vpc: aws.ToString(vpc.Vpc.VpcId)}

	t.Cleanup(func() {
		if _, err := client.DeleteVpc(context.Background(), &ec2.DeleteVpcInput{VpcId: vpc.Vpc.VpcId}); err != nil {
			t.Errorf("failed to delete the VPC: %v", err)
		}
	})

	network.subnets = []string{
		createEKSSubnet(t, client, network.vpc, "10.0.0.0/24", "a"),
		createEKSSubnet(t, client, network.vpc, "10.0.1.0/24", "b"),
	}

	return network
}

// createEKSSubnet creates a subnet in the availability zone of the suffix.
func createEKSSubnet(t *testing.T, client *ec2.Client, vpc, cidr, zone string) string {
	t.Helper()

	out, err := client.CreateSubnet(t.Context(), &ec2.CreateSubnetInput{
		VpcId:            aws.String(vpc),
		CidrBlock:        aws.String(cidr),
		AvailabilityZone: aws.String(testRegion() + zone),
	})
	if err != nil {
		t.Fatalf("failed to create subnet: %v", err)
	}

	t.Cleanup(func() {
		if _, err := client.DeleteSubnet(context.Background(), &ec2.DeleteSubnetInput{SubnetId: out.Subnet.SubnetId}); err != nil {
			t.Errorf("failed to delete the subnet: %v", err)
		}
	})

	return aws.ToString(out.Subnet.SubnetId)
}

func (n eksNetwork) securityGroup(t *testing.T, name string) string {
	t.Helper()

	client := newEC2Client(t)

	out, err := client.CreateSecurityGroup(t.Context(), &ec2.CreateSecurityGroupInput{
		GroupName:   aws.String(name),
		Description: aws.String(name),
		VpcId:       aws.String(n.vpc),
	})
	if err != nil {
		t.Fatalf("failed to create security group: %v", err)
	}

	t.Cleanup(func() {
		if _, err := client.DeleteSecurityGroup(context.Background(), &ec2.DeleteSecurityGroupInput{GroupId: out.GroupId}); err != nil {
			t.Errorf("failed to delete the security group: %v", err)
		}
	})

	return aws.ToString(out.GroupId)
}

// cluster returns the least CreateCluster accepts.
func (n eksNetwork) cluster(name string) *eks.CreateClusterInput {
	return &eks.CreateClusterInput{
		Name:               aws.String(name),
		RoleArn:            aws.String(eksClusterRole),
		ResourcesVpcConfig: &types.VpcConfigRequest{SubnetIds: slices.Clone(n.subnets)},
	}
}

// nodegroup returns the least CreateNodegroup accepts.
func (n eksNetwork) nodegroup(cluster, name string) *eks.CreateNodegroupInput {
	return &eks.CreateNodegroupInput{
		ClusterName:   aws.String(cluster),
		NodegroupName: aws.String(name),
		NodeRole:      aws.String(eksNodeRole),
		Subnets:       n.subnets[:1],
	}
}

func createEKSCluster(t *testing.T, client *eks.Client, input *eks.CreateClusterInput) *types.Cluster {
	t.Helper()

	out, err := client.CreateCluster(t.Context(), input)
	if err != nil {
		t.Fatalf("failed to create cluster: %v", err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteCluster(context.Background(), &eks.DeleteClusterInput{Name: input.Name})
	})

	return out.Cluster
}

func createEKSNodegroup(t *testing.T, client *eks.Client, input *eks.CreateNodegroupInput) *types.Nodegroup {
	t.Helper()

	out, err := client.CreateNodegroup(t.Context(), input)
	if err != nil {
		t.Fatalf("failed to create node group: %v", err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteNodegroup(context.Background(), &eks.DeleteNodegroupInput{
			ClusterName:   input.ClusterName,
			NodegroupName: input.NodegroupName,
		})
	})

	return out.Nodegroup
}

func describeEKSCluster(t *testing.T, client *eks.Client, name string) *types.Cluster {
	t.Helper()

	out, err := client.DescribeCluster(t.Context(), &eks.DescribeClusterInput{Name: aws.String(name)})
	if err != nil {
		t.Fatal(err)
	}

	return out.Cluster
}

func describeEKSNodegroup(t *testing.T, client *eks.Client, cluster, name string) *types.Nodegroup {
	t.Helper()

	out, err := client.DescribeNodegroup(t.Context(), &eks.DescribeNodegroupInput{
		ClusterName:   aws.String(cluster),
		NodegroupName: aws.String(name),
	})
	if err != nil {
		t.Fatal(err)
	}

	return out.Nodegroup
}

type eksRefusal struct {
	Code    string
	Status  int
	Message string
}

func eksRefusalOf(t *testing.T, err error) eksRefusal {
	t.Helper()

	var (
		apiErr  smithy.APIError
		httpErr *awshttp.ResponseError
	)

	if !errors.As(err, &apiErr) || !errors.As(err, &httpErr) {
		t.Fatalf("expected an API error, got %v", err)
	}

	return eksRefusal{Code: apiErr.ErrorCode(), Status: httpErr.HTTPStatusCode(), Message: apiErr.ErrorMessage()}
}

// eksConnection is what kubectl and Terraform read to reach a cluster. The
// values differ from run to run.
type eksConnection struct {
	Endpoint, Issuer, CertificateAuthority, VpcID, SecurityGroupID string
}

func eksConnectionOf(t *testing.T, cluster *types.Cluster) eksConnection {
	t.Helper()

	if cluster.Identity == nil || cluster.Identity.Oidc == nil ||
		cluster.CertificateAuthority == nil || cluster.ResourcesVpcConfig == nil {
		t.Fatalf("cluster %s misses its identity, certificate authority or VPC", aws.ToString(cluster.Name))
	}

	return eksConnection{
		Endpoint:             aws.ToString(cluster.Endpoint),
		Issuer:               aws.ToString(cluster.Identity.Oidc.Issuer),
		CertificateAuthority: aws.ToString(cluster.CertificateAuthority.Data),
		VpcID:                aws.ToString(cluster.ResourcesVpcConfig.VpcId),
		SecurityGroupID:      aws.ToString(cluster.ResourcesVpcConfig.ClusterSecurityGroupId),
	}
}

func checkEKSConnection(t *testing.T, got eksConnection, network eksNetwork) {
	t.Helper()

	issuerPrefix := "https://oidc.eks." + testRegion() + ".amazonaws.com/id/"
	if !strings.HasPrefix(got.Endpoint, "https://") || !strings.HasPrefix(got.Issuer, issuerPrefix) ||
		got.VpcID != network.vpc || !regexp.MustCompile(`^sg-[0-9a-f]{17}$`).MatchString(got.SecurityGroupID) {
		t.Errorf("connection = %+v, want VPC %s", got, network.vpc)
	}

	if data, err := base64.StdEncoding.DecodeString(got.CertificateAuthority); err != nil || len(data) == 0 {
		t.Errorf("certificate authority %q is not base64 data: %v", got.CertificateAuthority, err)
	}
}

// checkEKSTime checks that got was taken between start and now.
func checkEKSTime(t *testing.T, what string, got *time.Time, start time.Time) {
	t.Helper()

	if got == nil || got.Before(start.Add(-time.Second)) || got.After(time.Now().Add(time.Second)) {
		t.Errorf("%s = %v, want a time since %v", what, got, start)
	}
}

// fullEKSCluster sets every member the SDK has for an IPv4 cluster.
func fullEKSCluster(network eksNetwork, securityGroups []string) *eks.CreateClusterInput {
	input := network.cluster("eks-settings")
	input.Version = aws.String("1.33")
	input.ResourcesVpcConfig = &types.VpcConfigRequest{
		SubnetIds:             []string{network.subnets[1], network.subnets[0]},
		SecurityGroupIds:      securityGroups,
		EndpointPublicAccess:  aws.Bool(true),
		EndpointPrivateAccess: aws.Bool(true),
		PublicAccessCidrs:     []string{"203.0.113.0/24"},
	}
	input.Tags = map[string]string{"team": "platform", "env": "test"}
	input.EncryptionConfig = []types.EncryptionConfig{{
		Resources: []string{"secrets"},
		Provider:  &types.Provider{KeyArn: aws.String("arn:aws:kms:us-east-1:123456789012:key/eks")},
	}}
	input.Logging = &types.Logging{ClusterLogging: []types.LogSetup{
		{Types: []types.LogType{types.LogTypeApi, types.LogTypeAudit}, Enabled: aws.Bool(true)},
	}}
	input.AccessConfig = &types.CreateAccessConfigRequest{
		AuthenticationMode:                      types.AuthenticationModeApi,
		BootstrapClusterCreatorAdminPermissions: aws.Bool(false),
	}
	input.KubernetesNetworkConfig = &types.KubernetesNetworkConfigRequest{
		ServiceIpv4Cidr:      aws.String("172.20.0.0/16"),
		ElasticLoadBalancing: &types.ElasticLoadBalancing{Enabled: aws.Bool(true)},
	}
	input.UpgradePolicy = &types.UpgradePolicyRequest{SupportType: types.SupportTypeStandard}
	input.ZonalShiftConfig = &types.ZonalShiftConfigRequest{Enabled: aws.Bool(true)}
	input.RemoteNetworkConfig = &types.RemoteNetworkConfigRequest{
		RemoteNodeNetworks: []types.RemoteNodeNetwork{{Cidrs: []string{"192.168.10.0/24"}}},
		RemotePodNetworks:  []types.RemotePodNetwork{{Cidrs: []string{"192.168.20.0/24"}}},
	}
	input.ComputeConfig = &types.ComputeConfigRequest{
		Enabled:     aws.Bool(true),
		NodePools:   []string{"general-purpose", "system"},
		NodeRoleArn: aws.String(eksNodeRole),
	}
	input.StorageConfig = &types.StorageConfigRequest{BlockStorage: &types.BlockStorage{Enabled: aws.Bool(true)}}
	input.ControlPlaneScalingConfig = &types.ControlPlaneScalingConfig{Tier: types.ProvisionedControlPlaneTierTierXl}

	return input
}

func TestEKS_ClusterSettings(t *testing.T) {
	client := newEKSClient(t)
	network := newEKSNetwork(t)
	securityGroups := []string{network.securityGroup(t, "control-plane-b"), network.securityGroup(t, "control-plane-a")}

	settings := fullEKSCluster(network, securityGroups)

	private := network.cluster("eks-private")
	private.ResourcesVpcConfig.EndpointPublicAccess = aws.Bool(false)
	private.ResourcesVpcConfig.EndpointPrivateAccess = aws.Bool(true)

	ipv6 := network.cluster("eks-ipv6")
	ipv6.KubernetesNetworkConfig = &types.KubernetesNetworkConfigRequest{IpFamily: types.IpFamilyIpv6}

	outpost := network.cluster("eks-outpost")
	outpost.OutpostConfig = &types.OutpostConfigRequest{
		OutpostArns:              []string{"arn:aws:outposts:us-east-1:123456789012:outpost/op-0123456789abcdef0"},
		ControlPlaneInstanceType: aws.String("m5.large"),
		ControlPlanePlacement:    &types.ControlPlanePlacementRequest{GroupName: aws.String("control-plane")},
	}

	g := golden.New(t,
		golden.WithIgnoreFields("CreatedAt", "Endpoint", "Issuer", "ClusterSecurityGroupId", "VpcId",
			"SubnetIds", "SecurityGroupIds", "ServiceIpv6Cidr"),
		golden.WithIgnoreOrder(false),
	)

	var connections []eksConnection

	for _, input := range []*eks.CreateClusterInput{settings, network.cluster("eks-defaults"), private, ipv6, outpost} {
		start := time.Now()
		created := createEKSCluster(t, client, input)
		described := describeEKSCluster(t, client, aws.ToString(input.Name))

		checkEKSTime(t, "CreatedAt", described.CreatedAt, start)

		connection := eksConnectionOf(t, described)
		checkEKSConnection(t, connection, network)

		// Terraform reports drift if a second read answers differently.
		if first := eksConnectionOf(t, created); first != connection {
			t.Errorf("connection changed from %+v to %+v", first, connection)
		}

		vpc := described.ResourcesVpcConfig
		if !slices.Equal(vpc.SubnetIds, input.ResourcesVpcConfig.SubnetIds) ||
			!slices.Equal(vpc.SecurityGroupIds, input.ResourcesVpcConfig.SecurityGroupIds) {
			t.Errorf("subnets %v and security groups %v are not those asked for", vpc.SubnetIds, vpc.SecurityGroupIds)
		}

		connections = append(connections, connection)

		g.Assert(t.Name()+"_"+aws.ToString(input.Name), described)
	}

	// An IAM OIDC provider is made per issuer, so clusters must not share one.
	if a, b := connections[0], connections[1]; a.Issuer == b.Issuer || a.Endpoint == b.Endpoint {
		t.Errorf("two clusters share an issuer or endpoint: %+v and %+v", a, b)
	}

	if cidr := aws.ToString(describeEKSCluster(t, client, "eks-ipv6").KubernetesNetworkConfig.ServiceIpv6Cidr); !strings.HasPrefix(cidr, "fd") {
		t.Errorf("IPv6 service CIDR = %q", cidr)
	}
}

func TestEKS_ClusterLifecycle(t *testing.T) {
	client := newEKSClient(t)
	network := newEKSNetwork(t)
	ctx := t.Context()
	name := "eks-lifecycle"
	input := &eks.DeleteClusterInput{Name: aws.String(name)}
	got := map[string]any{}

	listed := func() bool {
		out, err := client.ListClusters(ctx, &eks.ListClustersInput{})
		if err != nil {
			t.Fatal(err)
		}

		return slices.Contains(out.Clusters, name)
	}

	createEKSCluster(t, client, network.cluster(name))
	createEKSNodegroup(t, client, network.nodegroup(name, "workers"))

	_, err := client.CreateCluster(ctx, network.cluster(name))
	got["createAgain"] = eksRefusalOf(t, err)

	_, err = client.DeleteCluster(ctx, input)
	got["deleteWithNodegroup"] = eksRefusalOf(t, err)
	got["listedBefore"] = listed()

	nodegroup, err := client.DeleteNodegroup(ctx, &eks.DeleteNodegroupInput{
		ClusterName:   aws.String(name),
		NodegroupName: aws.String("workers"),
	})
	if err != nil {
		t.Fatal(err)
	}

	got["deletedNodegroupStatus"] = nodegroup.Nodegroup.Status

	deleted, err := client.DeleteCluster(ctx, input)
	if err != nil {
		t.Fatal(err)
	}

	got["deletedStatus"] = deleted.Cluster.Status
	got["listedAfter"] = listed()

	// The ClusterDeleted waiter succeeds only on this error.
	_, err = client.DescribeCluster(ctx, &eks.DescribeClusterInput{Name: aws.String(name)})
	got["describeDeleted"] = eksRefusalOf(t, err)

	_, err = client.DeleteCluster(ctx, input)
	got["deleteAgain"] = eksRefusalOf(t, err)

	golden.New(t).Assert(t.Name(), got)
}

// A protected cluster stays, since kumo has no UpdateClusterConfig to lift the
// protection with, and so does its network.
func TestEKS_DeletionProtection(t *testing.T) {
	client := newEKSClient(t)
	ec2Client := newEC2Client(t)
	name := uniqueName("protected")

	vpc, err := ec2Client.CreateVpc(t.Context(), &ec2.CreateVpcInput{CidrBlock: aws.String("10.0.0.0/16")})
	if err != nil {
		t.Fatal(err)
	}

	network := eksNetwork{vpc: aws.ToString(vpc.Vpc.VpcId)}
	for cidr, zone := range map[string]string{"10.0.0.0/24": "a", "10.0.1.0/24": "b"} {
		out, err := ec2Client.CreateSubnet(t.Context(), &ec2.CreateSubnetInput{
			VpcId: vpc.Vpc.VpcId, CidrBlock: aws.String(cidr), AvailabilityZone: aws.String(testRegion() + zone),
		})
		if err != nil {
			t.Fatal(err)
		}

		network.subnets = append(network.subnets, aws.ToString(out.Subnet.SubnetId))
	}

	input := network.cluster(name)
	input.DeletionProtection = aws.Bool(true)
	createEKSCluster(t, client, input)

	_, err = client.DeleteCluster(t.Context(), &eks.DeleteClusterInput{Name: aws.String(name)})
	refusal := eksRefusalOf(t, err)
	refusal.Message = strings.ReplaceAll(refusal.Message, name, "NAME")

	described := describeEKSCluster(t, client, name)
	golden.New(t).Assert(t.Name(), map[string]any{
		"refusal":    refusal,
		"protection": described.DeletionProtection,
		"status":     described.Status,
	})
}

// eksSecurityGroup returns the security group, or nil if EC2 has none.
func eksSecurityGroup(t *testing.T, id string) *ec2types.SecurityGroup {
	t.Helper()

	out, err := newEC2Client(t).DescribeSecurityGroups(t.Context(), &ec2.DescribeSecurityGroupsInput{
		Filters: []ec2types.Filter{{Name: aws.String("group-id"), Values: []string{id}}},
	})
	if err != nil {
		t.Fatal(err)
	}

	if len(out.SecurityGroups) == 0 {
		return nil
	}

	return &out.SecurityGroups[0]
}

// A retried create, which the SDK sends with the token of the first one, gets
// the resource the first one made and makes nothing else.
func TestEKS_RetriedCreate(t *testing.T) {
	client := newEKSClient(t)
	network := newEKSNetwork(t)
	ctx := t.Context()
	name := uniqueName("retried")

	cluster := network.cluster(name)
	cluster.ClientRequestToken = aws.String(name + "-cluster")
	first := eksConnectionOf(t, createEKSCluster(t, client, cluster))

	retried, err := client.CreateCluster(ctx, cluster)
	if err != nil {
		t.Fatalf("retried CreateCluster: %v", err)
	}

	if got := eksConnectionOf(t, retried.Cluster); got != first {
		t.Errorf("retry answered %+v, the first create %+v", got, first)
	}

	nodegroup := network.nodegroup(name, "workers")
	nodegroup.ClientRequestToken = aws.String(name + "-nodegroup")
	created := createEKSNodegroup(t, client, nodegroup)

	again, err := client.CreateNodegroup(ctx, nodegroup)
	if err != nil {
		t.Fatalf("retried CreateNodegroup: %v", err)
	}

	if a, b := aws.ToString(created.Resources.AutoScalingGroups[0].Name), aws.ToString(again.Nodegroup.Resources.AutoScalingGroups[0].Name); a != b {
		t.Errorf("retry answered group %q, the first create %q", b, a)
	}

	// Anything but the first request is another create of the same name.
	got := map[string]eksRefusal{}

	cluster.ClientRequestToken = aws.String(name + "-other")
	_, err = client.CreateCluster(ctx, cluster)
	got["cluster with another token"] = eksRefusalOf(t, err)

	nodegroup.Labels = map[string]string{"changed": "yes"}
	_, err = client.CreateNodegroup(ctx, nodegroup)
	got["node group with other parameters"] = eksRefusalOf(t, err)

	for key, refusal := range got {
		refusal.Message = strings.ReplaceAll(refusal.Message, name, "NAME")
		got[key] = refusal
	}

	golden.New(t).Assert(t.Name(), got)

	// The VPC holds the security group of the cluster and its default one.
	groups, err := newEC2Client(t).DescribeSecurityGroups(ctx, &ec2.DescribeSecurityGroupsInput{
		Filters: []ec2types.Filter{{Name: aws.String("vpc-id"), Values: []string{network.vpc}}},
	})
	if err != nil {
		t.Fatal(err)
	}

	if ids := eksClusterGroups(groups.SecurityGroups, name); !slices.Equal(ids, []string{first.SecurityGroupID}) {
		t.Errorf("cluster security groups = %v, want only %s", ids, first.SecurityGroupID)
	}
}

// eksClusterGroups returns the IDs of the security groups EKS made for the
// cluster.
func eksClusterGroups(groups []ec2types.SecurityGroup, cluster string) []string {
	var ids []string

	for i := range groups {
		if strings.HasPrefix(aws.ToString(groups[i].GroupName), "eks-cluster-sg-"+cluster+"-") {
			ids = append(ids, aws.ToString(groups[i].GroupId))
		}
	}

	return ids
}

func TestEKS_NodegroupSettings(t *testing.T) {
	client := newEKSClient(t)
	network := newEKSNetwork(t)
	cluster := network.cluster("eks-nodegroups")
	cluster.Version = aws.String("1.33")
	createEKSCluster(t, client, cluster)

	custom := network.nodegroup("eks-nodegroups", "custom")
	custom.Subnets = []string{network.subnets[1], network.subnets[0]}
	custom.ScalingConfig = &types.NodegroupScalingConfig{
		MinSize:     aws.Int32(2),
		MaxSize:     aws.Int32(6),
		DesiredSize: aws.Int32(3),
	}
	custom.DiskSize = aws.Int32(80)
	custom.InstanceTypes = []string{"m5.large", "m5a.large"}
	custom.AmiType = types.AMITypesBottlerocketX8664
	custom.CapacityType = types.CapacityTypesSpot
	custom.RemoteAccess = &types.RemoteAccessConfig{
		Ec2SshKey:            aws.String("ops"),
		SourceSecurityGroups: []string{network.securityGroup(t, "ssh")},
	}
	custom.Labels = map[string]string{"pool": "batch"}
	custom.Taints = []types.Taint{{Key: aws.String("dedicated"), Value: aws.String("batch"), Effect: types.TaintEffectNoSchedule}}
	custom.UpdateConfig = &types.NodegroupUpdateConfig{MaxUnavailable: aws.Int32(2)}
	custom.Tags = map[string]string{"team": "data"}
	custom.Version = aws.String("1.33")
	custom.ReleaseVersion = aws.String("1.20.0-abcdef12")
	custom.NodeRepairConfig = &types.NodeRepairConfig{Enabled: aws.Bool(true), MaxParallelNodesRepairedCount: aws.Int32(2)}

	windows := network.nodegroup("eks-nodegroups", "windows")
	windows.AmiType = types.AMITypesWindowsCore2022X8664

	g := golden.New(t,
		golden.WithIgnoreFields("CreatedAt", "ModifiedAt", "NodegroupArn", "Subnets", "SourceSecurityGroups"),
		golden.WithIgnoreOrder(false),
	)

	for _, input := range []*eks.CreateNodegroupInput{custom, network.nodegroup("eks-nodegroups", "defaults"), windows} {
		name := aws.ToString(input.NodegroupName)
		start := time.Now()
		created := createEKSNodegroup(t, client, input)
		described := describeEKSNodegroup(t, client, "eks-nodegroups", name)

		checkEKSTime(t, "CreatedAt", described.CreatedAt, start)
		checkEKSTime(t, "ModifiedAt", described.ModifiedAt, start)

		arn := regexp.MustCompile(`^arn:aws:eks:` + testRegion() + `:\d{12}:nodegroup/eks-nodegroups/` + name + `/.+$`)
		if got := aws.ToString(described.NodegroupArn); !arn.MatchString(got) || got != aws.ToString(created.NodegroupArn) {
			t.Errorf("ARN = %q, created as %q", got, aws.ToString(created.NodegroupArn))
		}

		if !slices.Equal(described.Subnets, input.Subnets) {
			t.Errorf("subnets = %v, want %v", described.Subnets, input.Subnets)
		}

		if described.Resources == nil || len(described.Resources.AutoScalingGroups) != 1 {
			t.Fatalf("resources = %+v, want one Auto Scaling group", described.Resources)
		}

		// The group's name ends in a random ID.
		group := &described.Resources.AutoScalingGroups[0]
		if got := aws.ToString(group.Name); !strings.HasPrefix(got, "eks-"+name+"-") {
			t.Errorf("Auto Scaling group = %q", got)
		}

		group.Name = nil

		g.Assert(t.Name()+"_"+name, described)
	}
}

func TestEKS_Refusals(t *testing.T) {
	client := newEKSClient(t)
	network := newEKSNetwork(t)
	elsewhere := newEKSNetwork(t)
	sameZone := createEKSSubnet(t, newEC2Client(t), network.vpc, "10.0.2.0/24", "a")
	ctx := t.Context()
	createEKSCluster(t, client, network.cluster("eks-refusals"))
	createEKSNodegroup(t, client, network.nodegroup("eks-refusals", "workers"))

	got := map[string]eksRefusal{}

	clusters := refusedEKSClusters(network, elsewhere, sameZone)
	foreignGroup := elsewhere.securityGroup(t, "elsewhere")
	clusters["cluster with a security group of another VPC"] = func(in *eks.CreateClusterInput) {
		in.ResourcesVpcConfig.SecurityGroupIds = []string{foreignGroup}
	}

	for name, change := range clusters {
		input := network.cluster("eks-refused")
		change(input)

		_, err := client.CreateCluster(ctx, input)
		got[name] = eksRefusalOf(t, err)
	}

	for name, change := range refusedEKSNodegroups(elsewhere) {
		input := network.nodegroup("eks-refusals", "refused")
		change(input)

		_, err := client.CreateNodegroup(ctx, input)
		got[name] = eksRefusalOf(t, err)
	}

	_, err := client.DescribeNodegroup(ctx, &eks.DescribeNodegroupInput{
		ClusterName:   aws.String("eks-refusals"),
		NodegroupName: aws.String("unknown"),
	})
	got["unknown node group described"] = eksRefusalOf(t, err)

	_, err = client.DeleteNodegroup(ctx, &eks.DeleteNodegroupInput{
		ClusterName:   aws.String("eks-refusals"),
		NodegroupName: aws.String("unknown"),
	})
	got["unknown node group deleted"] = eksRefusalOf(t, err)

	_, err = client.ListNodegroups(ctx, &eks.ListNodegroupsInput{ClusterName: aws.String("eks-unknown")})
	got["node groups of an unknown cluster listed"] = eksRefusalOf(t, err)

	// IDs of EC2 differ from run to run.
	ids := regexp.MustCompile(`\b(vpc|sg|subnet)-[0-9a-f]{17}\b`)
	for name, refusal := range got {
		refusal.Message = ids.ReplaceAllString(refusal.Message, "$1-ID")
		got[name] = refusal
	}

	golden.New(t).Assert(t.Name(), got)
}

// refusedEKSClusters returns, by what is wrong, changes to a valid
// CreateCluster that EKS refuses.
func refusedEKSClusters(network, elsewhere eksNetwork, sameZone string) map[string]func(*eks.CreateClusterInput) {
	subnets := func(ids ...string) func(*eks.CreateClusterInput) {
		return func(in *eks.CreateClusterInput) { in.ResourcesVpcConfig.SubnetIds = ids }
	}
	name := func(name string) func(*eks.CreateClusterInput) {
		return func(in *eks.CreateClusterInput) { in.Name = aws.String(name) }
	}
	role := func(arn string) func(*eks.CreateClusterInput) {
		return func(in *eks.CreateClusterInput) { in.RoleArn = aws.String(arn) }
	}

	return map[string]func(*eks.CreateClusterInput){
		"cluster without a name":                 name(""),
		"cluster with a space in its name":       name("eks refused"),
		"cluster without a role":                 role(""),
		"cluster with a role that is no ARN":     role("eks-cluster-role"),
		"cluster of a version no longer offered": func(in *eks.CreateClusterInput) { in.Version = aws.String("1.29") },
		"cluster with one subnet":                subnets(network.subnets[0]),
		"cluster with an unknown subnet":         subnets(network.subnets[0], "subnet-00000000000000000"),
		"cluster with subnets of one zone":       subnets(network.subnets[0], sameZone),
		"cluster with subnets of two VPCs":       subnets(network.subnets[0], elsewhere.subnets[1]),
		"cluster with an unknown security group": func(in *eks.CreateClusterInput) {
			in.ResourcesVpcConfig.SecurityGroupIds = []string{"sg-00000000000000000"}
		},
		"cluster with a public service CIDR": func(in *eks.CreateClusterInput) {
			in.KubernetesNetworkConfig = &types.KubernetesNetworkConfigRequest{ServiceIpv4Cidr: aws.String("8.8.0.0/16")}
		},
		"cluster with an unknown authentication mode": func(in *eks.CreateClusterInput) {
			in.AccessConfig = &types.CreateAccessConfigRequest{AuthenticationMode: "IAM"}
		},
		"cluster with an unknown log type": func(in *eks.CreateClusterInput) {
			in.Logging = &types.Logging{ClusterLogging: []types.LogSetup{{Types: []types.LogType{"kubelet"}}}}
		},
	}
}

// refusedEKSNodegroups returns, by what is wrong, changes to a valid
// CreateNodegroup that EKS refuses.
func refusedEKSNodegroups(elsewhere eksNetwork) map[string]func(*eks.CreateNodegroupInput) {
	scaling := func(min, max, desired *int32) func(*eks.CreateNodegroupInput) {
		return func(in *eks.CreateNodegroupInput) {
			in.ScalingConfig = &types.NodegroupScalingConfig{MinSize: min, MaxSize: max, DesiredSize: desired}
		}
	}

	return map[string]func(*eks.CreateNodegroupInput){
		"node group without a name":      func(in *eks.CreateNodegroupInput) { in.NodegroupName = aws.String("") },
		"node group without a node role": func(in *eks.CreateNodegroupInput) { in.NodeRole = aws.String("") },
		"node group with a node role that is no ARN": func(in *eks.CreateNodegroupInput) {
			in.NodeRole = aws.String("eks-node-role")
		},
		"node group without subnets":        func(in *eks.CreateNodegroupInput) { in.Subnets = []string{} },
		"node group with an unknown subnet": func(in *eks.CreateNodegroupInput) { in.Subnets = []string{"subnet-00000000000000000"} },
		"node group outside the cluster VPC": func(in *eks.CreateNodegroupInput) {
			in.Subnets = elsewhere.subnets
		},
		"node group with an unknown security group": func(in *eks.CreateNodegroupInput) {
			in.RemoteAccess = &types.RemoteAccessConfig{Ec2SshKey: aws.String("ops"), SourceSecurityGroups: []string{"sg-00000000000000000"}}
		},
		"node group of an unknown cluster": func(in *eks.CreateNodegroupInput) { in.ClusterName = aws.String("eks-unknown") },
		"node group created again":         func(in *eks.CreateNodegroupInput) { in.NodegroupName = aws.String("workers") },
		"node group of another version":    func(in *eks.CreateNodegroupInput) { in.Version = aws.String("1.32") },
		"node group of an unknown capacity type": func(in *eks.CreateNodegroupInput) {
			in.CapacityType = "FREE"
		},
		"node group with part of a scaling config": scaling(aws.Int32(1), nil, nil),
		"node group with more than its maximum":    scaling(aws.Int32(5), aws.Int32(1), aws.Int32(5)),
		"node group with an unknown launch template": func(in *eks.CreateNodegroupInput) {
			in.LaunchTemplate = &types.LaunchTemplateSpecification{Name: aws.String("eks-unknown-template")}
		},
		"node group with a launch template and a disk size": func(in *eks.CreateNodegroupInput) {
			in.LaunchTemplate = &types.LaunchTemplateSpecification{Name: aws.String("eks-unknown-template")}
			in.DiskSize = aws.Int32(40)
		},
	}
}
