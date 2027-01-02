//go:build integration

package integration

import (
	"fmt"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ecs"
	"github.com/aws/aws-sdk-go-v2/service/ecs/types"
	"github.com/sivchari/golden"
)

func ecsTag(key, value string) types.Tag {
	return types.Tag{Key: aws.String(key), Value: aws.String(value)}
}

func ecsTagStrings(tags []types.Tag) []string {
	out := []string{}
	for _, tag := range tags {
		out = append(out, aws.ToString(tag.Key)+"="+aws.ToString(tag.Value))
	}

	return out
}

func listECSTags(t *testing.T, client *ecs.Client, arn *string) []string {
	t.Helper()

	out, err := client.ListTagsForResource(t.Context(), &ecs.ListTagsForResourceInput{ResourceArn: arn})
	if err != nil {
		t.Fatal(err)
	}

	return ecsTagStrings(out.Tags)
}

// The tags of each kind of resource are those it was created with, as changed by
// TagResource and UntagResource since, and describe actions report them on
// request only.
func TestECS_TagResource(t *testing.T) {
	client := newECSClient(t)
	ctx := t.Context()
	cluster := aws.String(uniqueECSName("tags"))
	created := []types.Tag{ecsTag("env", "test"), ecsTag("team", "a")}

	clusterOut, err := client.CreateCluster(ctx, &ecs.CreateClusterInput{ClusterName: cluster, Tags: created})
	if err != nil {
		t.Fatal(err)
	}

	createECSCluster(t, client, *cluster)

	definition := registerECSTask(t, client, &ecs.RegisterTaskDefinitionInput{
		Family: aws.String(uniqueECSName("tags")), Tags: created,
	}).TaskDefinitionArn

	service, err := client.CreateService(ctx, &ecs.CreateServiceInput{
		Cluster: cluster, ServiceName: aws.String("web"), TaskDefinition: definition,
		DesiredCount: aws.Int32(0), Tags: created,
	})
	if err != nil {
		t.Fatal(err)
	}

	ran, err := client.RunTask(ctx, &ecs.RunTaskInput{Cluster: cluster, TaskDefinition: definition, Tags: created})
	if err != nil {
		t.Fatal(err)
	}

	got := map[string][]string{}

	for kind, arn := range map[string]*string{
		"cluster": clusterOut.Cluster.ClusterArn, "task definition": definition,
		"service": service.Service.ServiceArn, "task": ran.Tasks[0].TaskArn,
	} {
		got[kind+" 1 created"] = listECSTags(t, client, arn)

		if _, err := client.TagResource(ctx, &ecs.TagResourceInput{
			ResourceArn: arn, Tags: []types.Tag{ecsTag("env", "prod"), ecsTag("owner", "b")},
		}); err != nil {
			t.Fatal(err)
		}

		got[kind+" 2 tagged"] = listECSTags(t, client, arn)

		if _, err := client.UntagResource(ctx, &ecs.UntagResourceInput{
			ResourceArn: arn, TagKeys: []string{"team", "none"},
		}); err != nil {
			t.Fatal(err)
		}

		got[kind+" 3 untagged"] = listECSTags(t, client, arn)
	}

	for name, include := range map[string][]types.ClusterField{
		"describe cluster": nil, "describe cluster with tags": {types.ClusterFieldTags},
	} {
		out, err := client.DescribeClusters(ctx, &ecs.DescribeClustersInput{Clusters: []string{*cluster}, Include: include})
		if err != nil {
			t.Fatal(err)
		}

		got[name] = ecsTagStrings(out.Clusters[0].Tags)
	}

	for name, include := range map[string][]types.TaskField{
		"describe task": nil, "describe task with tags": {types.TaskFieldTags},
	} {
		out, err := client.DescribeTasks(ctx, &ecs.DescribeTasksInput{
			Cluster: cluster, Tasks: []string{*ran.Tasks[0].TaskArn}, Include: include,
		})
		if err != nil {
			t.Fatal(err)
		}

		got[name] = ecsTagStrings(out.Tasks[0].Tags)
	}

	golden.New(t, golden.WithIgnoreOrder(false)).Assert(t.Name(), got)
}

// The restrictions of ECS on tags hold however the tags are given.
func TestECS_TagRefusals(t *testing.T) {
	client := newECSClient(t)
	ctx := t.Context()
	cluster := aws.String(uniqueECSName("tag-refusals"))
	createECSCluster(t, client, *cluster)
	definition := registerECSTask(t, client, &ecs.RegisterTaskDefinitionInput{Family: aws.String("tag-refusals")}).TaskDefinitionArn

	described, err := client.DescribeClusters(ctx, &ecs.DescribeClustersInput{Clusters: []string{*cluster}})
	if err != nil {
		t.Fatal(err)
	}

	arn := described.Clusters[0].ClusterArn
	missingService := aws.String(strings.Replace(*arn, ":cluster/", ":service/", 1) + "/none")

	tag := func(resource *string, tags ...types.Tag) error {
		_, err := client.TagResource(ctx, &ecs.TagResourceInput{ResourceArn: resource, Tags: tags})

		return err
	}
	numbered := func(count int) []types.Tag {
		tags := make([]types.Tag, count)
		for i := range tags {
			tags[i] = ecsTag(fmt.Sprintf("k%d", i), "v")
		}

		return tags
	}

	// The limits on lengths count characters, not bytes.
	if err := tag(arn, ecsTag(strings.Repeat("é", 128), strings.Repeat("é", 256))); err != nil {
		t.Errorf("tag of the longest key and value: %v", err)
	}

	if err := tag(arn, numbered(49)...); err != nil {
		t.Errorf("50 tags: %v", err)
	}

	if err := tag(arn, ecsTag("k0", "again")); err != nil {
		t.Errorf("change of one of 50 tags: %v", err)
	}

	reserved := []types.Tag{ecsTag("AWS:owner", "v")}
	got := map[string]string{
		"51st tag":              ecsCodeOf(t, tag(arn, ecsTag("one-more", "v"))),
		"key of 129 characters": ecsCodeOf(t, tag(definition, ecsTag(strings.Repeat("k", 129), "v"))),
		"value of 257":          ecsCodeOf(t, tag(definition, ecsTag("k", strings.Repeat("v", 257)))),
		"empty key":             ecsCodeOf(t, tag(definition, ecsTag("", "v"))),
		"reserved key":          ecsCodeOf(t, tag(definition, reserved...)),
		"reserved value":        ecsCodeOf(t, tag(definition, ecsTag("k", "aws:v"))),
		"one key twice":         ecsCodeOf(t, tag(definition, ecsTag("k", "1"), ecsTag("k", "2"))),
		"tag unknown service":   ecsCodeOf(t, tag(missingService, ecsTag("k", "v"))),
	}

	_, err = client.ListTagsForResource(ctx, &ecs.ListTagsForResourceInput{ResourceArn: missingService})
	got["list unknown service"] = ecsCodeOf(t, err)

	_, err = client.ListTagsForResource(ctx, &ecs.ListTagsForResourceInput{ResourceArn: aws.String(*arn + "-none")})
	got["list unknown cluster"] = ecsCodeOf(t, err)

	_, err = client.CreateCluster(ctx, &ecs.CreateClusterInput{ClusterName: cluster, Tags: reserved})
	got["create cluster"] = ecsCodeOf(t, err)

	_, err = client.RegisterTaskDefinition(ctx, &ecs.RegisterTaskDefinitionInput{
		Family: aws.String("tag-refusals"), Tags: reserved,
		ContainerDefinitions: []types.ContainerDefinition{{Name: aws.String("web"), Image: aws.String("nginx")}},
	})
	got["register task definition"] = ecsCodeOf(t, err)

	_, err = client.CreateService(ctx, &ecs.CreateServiceInput{
		Cluster: cluster, ServiceName: aws.String("web"), TaskDefinition: definition, Tags: reserved,
	})
	got["create service"] = ecsCodeOf(t, err)

	_, err = client.RunTask(ctx, &ecs.RunTaskInput{Cluster: cluster, TaskDefinition: definition, Tags: reserved})
	got["run task"] = ecsCodeOf(t, err)

	_, err = client.RunTask(ctx, &ecs.RunTaskInput{
		Cluster: cluster, TaskDefinition: definition, PropagateTags: types.PropagateTagsService,
	})
	got["run task with the tags of a service"] = ecsCodeOf(t, err)

	golden.New(t).Assert(t.Name(), got)
}

// Tasks take the tags of their service or task definition when asked to.
func TestECS_PropagateTags(t *testing.T) {
	client := newECSClient(t)
	ctx := t.Context()
	cluster := aws.String(uniqueECSName("propagate"))
	createECSCluster(t, client, *cluster)
	definition := registerECSTask(t, client, &ecs.RegisterTaskDefinitionInput{
		Family: aws.String(uniqueECSName("propagate")), Tags: []types.Tag{ecsTag("from", "definition")},
	}).TaskDefinitionArn

	got := map[string][]string{}

	for name, propagate := range map[string]types.PropagateTags{
		"none": "", "service": types.PropagateTagsService, "definition": types.PropagateTagsTaskDefinition,
	} {
		if _, err := client.CreateService(ctx, &ecs.CreateServiceInput{
			Cluster: cluster, ServiceName: aws.String(name), TaskDefinition: definition, DesiredCount: aws.Int32(1),
			PropagateTags: propagate, Tags: []types.Tag{ecsTag("from", "service")},
		}); err != nil {
			t.Fatal(err)
		}

		tasks, err := client.ListTasks(ctx, &ecs.ListTasksInput{Cluster: cluster, ServiceName: aws.String(name)})
		if err != nil {
			t.Fatal(err)
		}

		got["service propagating "+name] = listECSTags(t, client, aws.String(tasks.TaskArns[0]))
	}

	ran, err := client.RunTask(ctx, &ecs.RunTaskInput{
		Cluster: cluster, TaskDefinition: definition,
		PropagateTags: types.PropagateTagsTaskDefinition, Tags: []types.Tag{ecsTag("from-request", "yes")},
	})
	if err != nil {
		t.Fatal(err)
	}

	got["run task propagating definition"] = listECSTags(t, client, ran.Tasks[0].TaskArn)

	golden.New(t, golden.WithIgnoreOrder(false)).Assert(t.Name(), got)
}
