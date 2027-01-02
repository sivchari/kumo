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

// eksClusterInput returns the least CreateCluster accepts.
func eksClusterInput(name string) *eks.CreateClusterInput {
	return &eks.CreateClusterInput{
		Name:               aws.String(name),
		RoleArn:            aws.String(eksClusterRole),
		ResourcesVpcConfig: &types.VpcConfigRequest{SubnetIds: []string{"subnet-11111111", "subnet-22222222"}},
	}
}

// eksNodegroupInput returns the least CreateNodegroup accepts.
func eksNodegroupInput(cluster, name string) *eks.CreateNodegroupInput {
	return &eks.CreateNodegroupInput{
		ClusterName:   aws.String(cluster),
		NodegroupName: aws.String(name),
		NodeRole:      aws.String(eksNodeRole),
		Subnets:       []string{"subnet-11111111"},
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

func checkEKSConnection(t *testing.T, got eksConnection) {
	t.Helper()

	issuerPrefix := "https://oidc.eks." + testRegion() + ".amazonaws.com/id/"
	if !strings.HasPrefix(got.Endpoint, "https://") || !strings.HasPrefix(got.Issuer, issuerPrefix) ||
		!strings.HasPrefix(got.VpcID, "vpc-") || !strings.HasPrefix(got.SecurityGroupID, "sg-") {
		t.Errorf("connection = %+v", got)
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

func TestEKS_ClusterSettings(t *testing.T) {
	client := newEKSClient(t)

	settings := eksClusterInput("eks-settings")
	settings.Version = aws.String("1.33")
	settings.ResourcesVpcConfig = &types.VpcConfigRequest{
		SubnetIds:             []string{"subnet-22222222", "subnet-11111111"},
		SecurityGroupIds:      []string{"sg-22222222", "sg-11111111"},
		EndpointPublicAccess:  aws.Bool(true),
		EndpointPrivateAccess: aws.Bool(true),
		PublicAccessCidrs:     []string{"203.0.113.0/24"},
	}
	settings.Tags = map[string]string{"team": "platform", "env": "test"}
	settings.EncryptionConfig = []types.EncryptionConfig{{
		Resources: []string{"secrets"},
		Provider:  &types.Provider{KeyArn: aws.String("arn:aws:kms:us-east-1:123456789012:key/eks")},
	}}
	settings.Logging = &types.Logging{ClusterLogging: []types.LogSetup{
		{Types: []types.LogType{types.LogTypeApi, types.LogTypeAudit}, Enabled: aws.Bool(true)},
	}}
	settings.AccessConfig = &types.CreateAccessConfigRequest{
		AuthenticationMode:                      types.AuthenticationModeApi,
		BootstrapClusterCreatorAdminPermissions: aws.Bool(false),
	}

	private := eksClusterInput("eks-private")
	private.ResourcesVpcConfig.EndpointPublicAccess = aws.Bool(false)
	private.ResourcesVpcConfig.EndpointPrivateAccess = aws.Bool(true)

	g := golden.New(t,
		golden.WithIgnoreFields("CreatedAt", "Endpoint", "Issuer", "ClusterSecurityGroupId", "VpcId"),
		golden.WithIgnoreOrder(false),
	)

	var connections []eksConnection

	for _, input := range []*eks.CreateClusterInput{settings, eksClusterInput("eks-defaults"), private} {
		start := time.Now()
		created := createEKSCluster(t, client, input)
		described := describeEKSCluster(t, client, aws.ToString(input.Name))

		checkEKSTime(t, "CreatedAt", described.CreatedAt, start)

		connection := eksConnectionOf(t, described)
		checkEKSConnection(t, connection)

		// Terraform reports drift if a second read answers differently.
		if first := eksConnectionOf(t, created); first != connection {
			t.Errorf("connection changed from %+v to %+v", first, connection)
		}

		connections = append(connections, connection)

		g.Assert(t.Name()+"_"+aws.ToString(input.Name), described)
	}

	// An IAM OIDC provider is made per issuer, so clusters must not share one.
	if a, b := connections[0], connections[1]; a.Issuer == b.Issuer || a.Endpoint == b.Endpoint {
		t.Errorf("two clusters share an issuer or endpoint: %+v and %+v", a, b)
	}
}

func TestEKS_ClusterLifecycle(t *testing.T) {
	client := newEKSClient(t)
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

	createEKSCluster(t, client, eksClusterInput(name))
	createEKSNodegroup(t, client, eksNodegroupInput(name, "workers"))

	_, err := client.CreateCluster(ctx, eksClusterInput(name))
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

func TestEKS_NodegroupSettings(t *testing.T) {
	client := newEKSClient(t)
	cluster := eksClusterInput("eks-nodegroups")
	cluster.Version = aws.String("1.33")
	createEKSCluster(t, client, cluster)

	custom := eksNodegroupInput("eks-nodegroups", "custom")
	custom.Subnets = []string{"subnet-22222222", "subnet-11111111"}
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
		SourceSecurityGroups: []string{"sg-33333333"},
	}
	custom.Labels = map[string]string{"pool": "batch"}
	custom.Taints = []types.Taint{{Key: aws.String("dedicated"), Value: aws.String("batch"), Effect: types.TaintEffectNoSchedule}}
	custom.UpdateConfig = &types.NodegroupUpdateConfig{MaxUnavailable: aws.Int32(2)}
	custom.Tags = map[string]string{"team": "data"}

	g := golden.New(t,
		golden.WithIgnoreFields("CreatedAt", "ModifiedAt", "NodegroupArn"),
		golden.WithIgnoreOrder(false),
	)

	for _, input := range []*eks.CreateNodegroupInput{custom, eksNodegroupInput("eks-nodegroups", "defaults")} {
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

	templated := eksNodegroupInput("eks-nodegroups", "templated")
	templated.LaunchTemplate = &types.LaunchTemplateSpecification{Name: aws.String("nodes"), Version: aws.String("3")}
	createEKSNodegroup(t, client, templated)
	g.Assert(t.Name()+"_templated", describeEKSNodegroup(t, client, "eks-nodegroups", "templated").LaunchTemplate)
}

func TestEKS_Refusals(t *testing.T) {
	client := newEKSClient(t)
	ctx := t.Context()
	createEKSCluster(t, client, eksClusterInput("eks-refusals"))
	createEKSNodegroup(t, client, eksNodegroupInput("eks-refusals", "workers"))

	got := map[string]eksRefusal{}

	noName := eksClusterInput("")
	_, err := client.CreateCluster(ctx, noName)
	got["cluster without a name"] = eksRefusalOf(t, err)

	noRole := eksClusterInput("eks-refused")
	noRole.RoleArn = aws.String("")
	_, err = client.CreateCluster(ctx, noRole)
	got["cluster without a role"] = eksRefusalOf(t, err)

	noNodeRole := eksNodegroupInput("eks-refusals", "refused")
	noNodeRole.NodeRole = aws.String("")

	noSubnets := eksNodegroupInput("eks-refusals", "refused")
	noSubnets.Subnets = []string{}

	for name, input := range map[string]*eks.CreateNodegroupInput{
		"node group without a name":        eksNodegroupInput("eks-refusals", ""),
		"node group without a node role":   noNodeRole,
		"node group without subnets":       noSubnets,
		"node group of an unknown cluster": eksNodegroupInput("eks-unknown", "workers"),
		"node group created again":         eksNodegroupInput("eks-refusals", "workers"),
	} {
		_, err := client.CreateNodegroup(ctx, input)
		got[name] = eksRefusalOf(t, err)
	}

	_, err = client.DescribeNodegroup(ctx, &eks.DescribeNodegroupInput{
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

	golden.New(t).Assert(t.Name(), got)
}
