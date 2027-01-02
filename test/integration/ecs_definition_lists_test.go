//go:build integration

package integration

import (
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ecs"
	"github.com/aws/aws-sdk-go-v2/service/ecs/types"
	"github.com/sivchari/golden"
)

// Task definitions are listed by family and status in the order of their
// revisions, and the deregistered ones can be deleted.
func TestECS_ListAndDeleteTaskDefinitions(t *testing.T) {
	client := newECSClient(t)
	ctx := t.Context()
	prefix := uniqueECSName("listed")
	family, retired := prefix+"-a", prefix+"-b"
	register := func(family string) {
		t.Helper()
		registerECSTask(t, client, &ecs.RegisterTaskDefinitionInput{Family: aws.String(family)})
	}
	deregister := func(ref string) {
		t.Helper()

		if _, err := client.DeregisterTaskDefinition(ctx, &ecs.DeregisterTaskDefinitionInput{
			TaskDefinition: aws.String(ref),
		}); err != nil {
			t.Fatal(err)
		}
	}
	// Names are compared without what differs between runs.
	short := func(arn string) string {
		return strings.TrimPrefix(arn[strings.LastIndex(arn, "/")+1:], prefix)
	}

	// Enough revisions that their order as numbers differs from that as text.
	for range 11 {
		register(family)
	}

	register(retired)
	deregister(family + ":1")
	deregister(retired + ":1")

	got := map[string]any{}
	list := func(step string, in ecs.ListTaskDefinitionsInput) {
		t.Helper()

		pages := [][]string{}

		paginator := ecs.NewListTaskDefinitionsPaginator(client, &in)
		for paginator.HasMorePages() {
			out, err := paginator.NextPage(ctx)
			if err != nil {
				t.Fatal(err)
			}

			page := []string{}
			for _, arn := range out.TaskDefinitionArns {
				page = append(page, short(arn))
			}

			pages = append(pages, page)
		}

		got[step] = pages
	}
	families := func(step string, status types.TaskDefinitionFamilyStatus) {
		t.Helper()

		out, err := client.ListTaskDefinitionFamilies(ctx, &ecs.ListTaskDefinitionFamiliesInput{
			FamilyPrefix: aws.String(prefix), Status: status,
		})
		if err != nil {
			t.Fatal(err)
		}

		names := []string{}
		for _, name := range out.Families {
			names = append(names, short(name))
		}

		got[step] = names
	}

	list("1 active", ecs.ListTaskDefinitionsInput{FamilyPrefix: &family, MaxResults: aws.Int32(4)})
	list("2 newest first", ecs.ListTaskDefinitionsInput{
		FamilyPrefix: &family, MaxResults: aws.Int32(4), Sort: types.SortOrderDesc,
	})
	list("3 inactive", ecs.ListTaskDefinitionsInput{FamilyPrefix: &family, Status: types.TaskDefinitionStatusInactive})
	// The prefix of the definitions is a whole family name, that of families is not.
	list("4 part of a family name", ecs.ListTaskDefinitionsInput{FamilyPrefix: &prefix})
	families("5 families", "")
	families("6 active families", types.TaskDefinitionFamilyStatusActive)
	families("7 inactive families", types.TaskDefinitionFamilyStatusInactive)

	deleted, err := client.DeleteTaskDefinitions(ctx, &ecs.DeleteTaskDefinitionsInput{
		TaskDefinitions: []string{family + ":1", family + ":2", family + ":99"},
	})
	if err != nil {
		t.Fatal(err)
	}

	result := map[string]string{}
	for _, definition := range deleted.TaskDefinitions {
		result[short(aws.ToString(definition.TaskDefinitionArn))] = string(definition.Status)
	}

	for _, failure := range deleted.Failures {
		result[short(aws.ToString(failure.Arn))] = aws.ToString(failure.Reason)
	}

	got["8 delete"] = result

	list("9 being deleted", ecs.ListTaskDefinitionsInput{
		FamilyPrefix: &family, Status: types.TaskDefinitionStatusDeleteInProgress,
	})
	list("10 inactive after delete", ecs.ListTaskDefinitionsInput{
		FamilyPrefix: &family, Status: types.TaskDefinitionStatusInactive,
	})

	_, err = client.DeregisterTaskDefinition(ctx, &ecs.DeregisterTaskDefinitionInput{
		TaskDefinition: aws.String(family + ":1"),
	})
	got["11 deregister what is being deleted"] = ecsCodeOf(t, err)

	_, err = client.DeleteTaskDefinitions(ctx, &ecs.DeleteTaskDefinitionsInput{TaskDefinitions: []string{family}})
	got["12 delete without a revision"] = ecsCodeOf(t, err)

	revision := registerECSTask(t, client, &ecs.RegisterTaskDefinitionInput{Family: &family}).Revision
	got["13 next revision"] = revision

	golden.New(t, golden.WithIgnoreOrder(false)).Assert(t.Name(), got)
}
