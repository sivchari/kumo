//go:build integration

package integration

import (
	"slices"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ecs"
	"github.com/aws/aws-sdk-go-v2/service/ecs/types"
	"github.com/sivchari/golden"
)

// A cluster is described with its settings and capacity providers as created
// and changed since, which Terraform reads back.
func TestECS_ClusterSettings(t *testing.T) {
	client := newECSClient(t)
	ctx := t.Context()
	name := aws.String(uniqueECSName("settings"))
	got := map[string]any{}

	if _, err := client.CreateCluster(ctx, &ecs.CreateClusterInput{
		ClusterName: name,
		Configuration: &types.ClusterConfiguration{ExecuteCommandConfiguration: &types.ExecuteCommandConfiguration{
			Logging: types.ExecuteCommandLoggingDefault,
		}},
		Tags: []types.Tag{ecsTag("env", "test")},
	}); err != nil {
		t.Fatal(err)
	}

	createECSCluster(t, client, *name)

	describe := func(step string, include ...types.ClusterField) {
		t.Helper()

		out, err := client.DescribeClusters(ctx, &ecs.DescribeClustersInput{Clusters: []string{*name}, Include: include})
		if err != nil {
			t.Fatal(err)
		}

		cluster := out.Clusters[0]
		got[step] = map[string]any{
			"settings": cluster.Settings, "configuration": cluster.Configuration, "connect": cluster.ServiceConnectDefaults,
			"providers": cluster.CapacityProviders, "strategy": cluster.DefaultCapacityProviderStrategy,
		}
	}
	all := []types.ClusterField{types.ClusterFieldSettings, types.ClusterFieldConfigurations}

	describe("1 created", all...)
	describe("2 nothing included")

	if _, err := client.UpdateCluster(ctx, &ecs.UpdateClusterInput{
		Cluster: name,
		ServiceConnectDefaults: &types.ClusterServiceConnectDefaultsRequest{
			Namespace: aws.String("arn:aws:servicediscovery:us-east-1:000000000000:namespace/ns-one"),
		},
	}); err != nil {
		t.Fatal(err)
	}

	if _, err := client.UpdateClusterSettings(ctx, &ecs.UpdateClusterSettingsInput{
		Cluster: name, Settings: []types.ClusterSetting{{
			Name: types.ClusterSettingNameContainerInsights, Value: aws.String("enhanced"),
		}},
	}); err != nil {
		t.Fatal(err)
	}

	describe("3 updated", all...)

	strategy := []types.CapacityProviderStrategyItem{{CapacityProvider: aws.String("FARGATE_SPOT"), Weight: 1}}
	put := func(providers []string, strategy []types.CapacityProviderStrategyItem) error {
		_, err := client.PutClusterCapacityProviders(ctx, &ecs.PutClusterCapacityProvidersInput{
			Cluster: name, CapacityProviders: providers, DefaultCapacityProviderStrategy: strategy,
		})

		return err
	}

	if err := put([]string{"FARGATE", "FARGATE_SPOT"}, strategy); err != nil {
		t.Fatal(err)
	}

	describe("4 with capacity providers")

	got["5 unknown provider"] = ecsCodeOf(t, put([]string{"none"}, []types.CapacityProviderStrategyItem{}))
	got["6 strategy of another provider"] = ecsCodeOf(t, put([]string{"FARGATE"}, strategy))

	if err := put([]string{}, []types.CapacityProviderStrategyItem{}); err != nil {
		t.Fatal(err)
	}

	describe("7 without capacity providers")

	_, err := client.UpdateClusterSettings(ctx, &ecs.UpdateClusterSettingsInput{
		Cluster: name, Settings: []types.ClusterSetting{{
			Name: types.ClusterSettingNameContainerInsights, Value: aws.String("on"),
		}},
	})
	got["8 bad setting"] = ecsCodeOf(t, err)

	_, err = client.UpdateCluster(ctx, &ecs.UpdateClusterInput{Cluster: aws.String(*name + "-none")})
	got["9 unknown cluster"] = ecsCodeOf(t, err)

	golden.New(t).Assert(t.Name(), got)
}

// The clusters come page by page, each once.
func TestECS_ListClusters(t *testing.T) {
	client := newECSClient(t)
	ctx := t.Context()
	prefix := uniqueECSName("paged")

	for _, suffix := range []string{"-c", "-a", "-b"} {
		createECSCluster(t, client, prefix+suffix)
	}

	var arns []string

	paginator := ecs.NewListClustersPaginator(client, &ecs.ListClustersInput{MaxResults: aws.Int32(2)})
	for paginator.HasMorePages() {
		out, err := paginator.NextPage(ctx)
		if err != nil {
			t.Fatal(err)
		}

		if len(out.ClusterArns) > 2 {
			t.Fatalf("page of %d clusters", len(out.ClusterArns))
		}

		arns = append(arns, out.ClusterArns...)
	}

	// Other tests have clusters too, so what is checked is the whole sequence.
	if !slices.IsSorted(arns) || len(slices.Compact(slices.Clone(arns))) != len(arns) {
		t.Errorf("clusters are not listed once each in order: %v", arns)
	}

	whole, err := client.ListClusters(ctx, &ecs.ListClustersInput{MaxResults: aws.Int32(100)})
	if err != nil {
		t.Fatal(err)
	}

	if whole.NextToken == nil && !slices.Equal(arns, whole.ClusterArns) {
		t.Errorf("pages give %d clusters, one request %d", len(arns), len(whole.ClusterArns))
	}
}
