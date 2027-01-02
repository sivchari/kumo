//go:build integration

package integration

import (
	"fmt"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/eks"
	"github.com/aws/aws-sdk-go-v2/service/eks/types"
	"github.com/sivchari/golden"
)

type eksPage struct {
	Names []string
	More  bool
}

// listEKSNodegroups returns one page of node group names and its token.
func listEKSNodegroups(t *testing.T, client *eks.Client, cluster string, size int32, token *string) (eksPage, *string) {
	t.Helper()

	input := &eks.ListNodegroupsInput{ClusterName: aws.String(cluster), NextToken: token}
	if size != 0 {
		input.MaxResults = aws.Int32(size)
	}

	out, err := client.ListNodegroups(t.Context(), input)
	if err != nil {
		t.Fatal(err)
	}

	return eksPage{Names: out.Nodegroups, More: out.NextToken != nil}, out.NextToken
}

// Other tests own clusters too, so only the ones created here are compared.
func TestEKS_ListClustersPaging(t *testing.T) {
	client := newEKSClient(t)
	network := newEKSNetwork(t)
	prefix := uniqueName("paging") + "-"

	for _, suffix := range []string{"c", "a", "b"} {
		createEKSCluster(t, client, network.cluster(prefix+suffix))
	}

	var listed []string

	paginator := eks.NewListClustersPaginator(client,
		&eks.ListClustersInput{MaxResults: aws.Int32(1)},
		func(o *eks.ListClustersPaginatorOptions) { o.StopOnDuplicateToken = true },
	)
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

	refusals := map[string]eksRefusal{}

	for name, input := range map[string]*eks.ListClustersInput{
		"maxResults 0":   {MaxResults: aws.Int32(0)},
		"maxResults 101": {MaxResults: aws.Int32(101)},
		"unknown token":  {NextToken: aws.String("unknown")},
	} {
		_, err := client.ListClusters(t.Context(), input)
		refusals[name] = eksRefusalOf(t, err)
	}

	golden.New(t, golden.WithIgnoreOrder(false)).Assert(t.Name(), map[string]any{
		"names":    listed,
		"refusals": refusals,
	})
}

func TestEKS_ListNodegroupsPaging(t *testing.T) {
	client := newEKSClient(t)
	network := newEKSNetwork(t)
	few, many := uniqueName("few"), uniqueName("many")

	createEKSCluster(t, client, network.cluster(few))
	createEKSCluster(t, client, network.cluster(many))

	// Node groups without nodes, as only their names matter here.
	create := func(cluster, name string) {
		input := network.nodegroup(cluster, name)
		input.ScalingConfig = &types.NodegroupScalingConfig{MinSize: aws.Int32(0), MaxSize: aws.Int32(1), DesiredSize: aws.Int32(0)}
		createEKSNodegroup(t, client, input)
	}

	for _, name := range []string{"d", "b", "a", "c"} {
		create(few, name)
	}

	// One more than the page EKS returns without maxResults.
	for i := range 101 {
		create(many, fmt.Sprintf("ng-%03d", i))
	}

	first, token := listEKSNodegroups(t, client, few, 2, nil)

	_, err := client.ListNodegroups(t.Context(), &eks.ListNodegroupsInput{ClusterName: aws.String(many), NextToken: token})
	ofAnotherCluster := eksRefusalOf(t, err)

	_, err = client.ListClusters(t.Context(), &eks.ListClustersInput{NextToken: token})
	ofAnotherList := eksRefusalOf(t, err)

	// The token stays good after the names before and at it are deleted.
	for _, name := range []string{"a", "c"} {
		if _, err := client.DeleteNodegroup(t.Context(), &eks.DeleteNodegroupInput{
			ClusterName:   aws.String(few),
			NodegroupName: aws.String(name),
		}); err != nil {
			t.Fatal(err)
		}
	}

	rest, _ := listEKSNodegroups(t, client, few, 2, token)
	exact, _ := listEKSNodegroups(t, client, few, 2, nil)

	unasked, next := listEKSNodegroups(t, client, many, 0, nil)
	last, _ := listEKSNodegroups(t, client, many, 100, next)

	golden.New(t, golden.WithIgnoreOrder(false)).Assert(t.Name(), map[string]any{
		"first":                    first,
		"rest":                     rest,
		"exactly one page":         exact,
		"without maxResults":       map[string]any{"count": len(unasked.Names), "more": unasked.More},
		"after it":                 last,
		"token of another cluster": ofAnotherCluster,
		"token of another list":    ofAnotherList,
	})
}
