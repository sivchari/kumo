//go:build integration

package integration

import (
	"context"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/eks"
	"github.com/aws/aws-sdk-go-v2/service/eks/types"
	"github.com/sivchari/golden"
)

func createEKSPagingCluster(t *testing.T, client *eks.Client, name string) {
	t.Helper()

	_, err := client.CreateCluster(t.Context(), &eks.CreateClusterInput{
		Name:               aws.String(name),
		RoleArn:            aws.String("arn:aws:iam::123456789012:role/eks-cluster-role"),
		ResourcesVpcConfig: &types.VpcConfigRequest{SubnetIds: []string{"subnet-12345678"}},
	})
	if err != nil {
		t.Fatalf("failed to create cluster: %v", err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteCluster(context.Background(), &eks.DeleteClusterInput{Name: aws.String(name)})
	})
}

func createEKSPagingNodegroup(t *testing.T, client *eks.Client, cluster, name string) {
	t.Helper()

	_, err := client.CreateNodegroup(t.Context(), &eks.CreateNodegroupInput{
		ClusterName:   aws.String(cluster),
		NodegroupName: aws.String(name),
		NodeRole:      aws.String("arn:aws:iam::123456789012:role/eks-nodegroup-role"),
		Subnets:       []string{"subnet-12345678"},
	})
	if err != nil {
		t.Fatalf("failed to create nodegroup: %v", err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteNodegroup(context.Background(), &eks.DeleteNodegroupInput{
			ClusterName:   aws.String(cluster),
			NodegroupName: aws.String(name),
		})
	})
}

// Other tests own clusters too, so only the ones created here are compared.
func TestEKS_ListClustersPaging(t *testing.T) {
	client := newEKSClient(t)
	prefix := uniqueName("paging") + "-"

	for _, suffix := range []string{"c", "a", "b"} {
		createEKSPagingCluster(t, client, prefix+suffix)
	}

	var listed []string

	paginator := eks.NewListClustersPaginator(client, &eks.ListClustersInput{MaxResults: aws.Int32(1)})
	for paginator.HasMorePages() {
		page, err := paginator.NextPage(t.Context())
		if err != nil {
			t.Fatal(err)
		}

		if len(page.Clusters) > 1 {
			t.Fatalf("page holds %d clusters, want at most 1", len(page.Clusters))
		}

		for _, name := range page.Clusters {
			if suffix, ok := strings.CutPrefix(name, prefix); ok {
				listed = append(listed, suffix)
			}
		}
	}

	golden.New(t, golden.WithIgnoreOrder(false)).Assert(t.Name()+"_names", listed)

	_, err := client.ListClusters(t.Context(), &eks.ListClustersInput{MaxResults: aws.Int32(101)})
	golden.New(t).Assert(t.Name()+"_maxResults", pageSizeRefusalOf(t, err))

	_, err = client.ListClusters(t.Context(), &eks.ListClustersInput{NextToken: aws.String("unknown")})
	golden.New(t).Assert(t.Name()+"_nextToken", pageSizeRefusalOf(t, err))
}

func TestEKS_ListNodegroupsPaging(t *testing.T) {
	client := newEKSClient(t)
	cluster := uniqueName("nodegroup-paging")
	createEKSPagingCluster(t, client, cluster)

	for _, name := range []string{"c", "a", "b"} {
		createEKSPagingNodegroup(t, client, cluster, name)
	}

	g := golden.New(t, golden.WithIgnoreFields("NextToken", "ResultMetadata"), golden.WithIgnoreOrder(false))

	first, err := client.ListNodegroups(t.Context(), &eks.ListNodegroupsInput{
		ClusterName: aws.String(cluster),
		MaxResults:  aws.Int32(2),
	})
	if err != nil {
		t.Fatal(err)
	}

	g.Assert(t.Name()+"_first", first)

	// The token stays valid after the node group it points at is deleted.
	if _, err := client.DeleteNodegroup(t.Context(), &eks.DeleteNodegroupInput{
		ClusterName:   aws.String(cluster),
		NodegroupName: aws.String("c"),
	}); err != nil {
		t.Fatal(err)
	}

	rest, err := client.ListNodegroups(t.Context(), &eks.ListNodegroupsInput{
		ClusterName: aws.String(cluster),
		MaxResults:  aws.Int32(2),
		NextToken:   first.NextToken,
	})
	if err != nil {
		t.Fatal(err)
	}

	g.Assert(t.Name()+"_rest", rest)

	_, err = client.ListClusters(t.Context(), &eks.ListClustersInput{NextToken: first.NextToken})
	golden.New(t).Assert(t.Name()+"_foreignToken", pageSizeRefusalOf(t, err))
}
