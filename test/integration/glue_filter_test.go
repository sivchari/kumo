//go:build integration

package integration

import (
	"context"
	"maps"
	"slices"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/glue"
	"github.com/aws/aws-sdk-go-v2/service/glue/types"
)

func TestGlue_GetTablesExpression(t *testing.T) {
	client := newGlueClient(t)
	ctx := t.Context()
	database := uniqueName("expression_database")

	if _, err := client.CreateDatabase(ctx, &glue.CreateDatabaseInput{
		DatabaseInput: &types.DatabaseInput{Name: aws.String(database)},
	}); err != nil {
		t.Fatal(err)
	}

	deleteGlueDatabaseAtEnd(t, client, database)

	for _, name := range []string{"orders", "orders_old", "users"} {
		if _, err := client.CreateTable(ctx, &glue.CreateTableInput{
			DatabaseName: aws.String(database), TableInput: &types.TableInput{Name: aws.String(name)},
		}); err != nil {
			t.Fatal(err)
		}
	}

	out, err := client.GetTables(ctx, &glue.GetTablesInput{
		DatabaseName: aws.String(database), Expression: aws.String("orders*"),
	})
	if err != nil {
		t.Fatal(err)
	}

	got := make([]string, 0, len(out.TableList))
	for _, table := range out.TableList {
		got = append(got, aws.ToString(table.Name))
	}

	if want := []string{"orders", "orders_old"}; !slices.Equal(got, want) {
		t.Errorf("tables matching orders* = %q, want %q", got, want)
	}

	_, err = client.GetTables(ctx, &glue.GetTablesInput{DatabaseName: aws.String(database), Expression: aws.String("(")})
	assertAPIErrorCode(t, err, "InvalidInputException")
}

func TestGlue_TagsAtCreation(t *testing.T) {
	client := newGlueClient(t)
	ctx := t.Context()
	job := uniqueName("tagged-job")
	arn := "arn:aws:glue:us-east-1:000000000000:job/" + job
	want := map[string]string{"team": "data"}

	if _, err := client.CreateJob(ctx, &glue.CreateJobInput{
		Name: aws.String(job), Role: aws.String("arn:aws:iam::000000000000:role/GlueRole"),
		Command: &types.JobCommand{Name: aws.String("glueetl")}, Tags: want,
	}); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteJob(context.Background(), &glue.DeleteJobInput{JobName: aws.String(job)})
	})

	out, err := client.GetTags(ctx, &glue.GetTagsInput{ResourceArn: aws.String(arn)})
	if err != nil {
		t.Fatal(err)
	}

	if !maps.Equal(out.Tags, want) {
		t.Errorf("GetTags = %v, want %v", out.Tags, want)
	}

	if _, err := client.DeleteJob(ctx, &glue.DeleteJobInput{JobName: aws.String(job)}); err != nil {
		t.Fatal(err)
	}

	_, err = client.GetTags(ctx, &glue.GetTagsInput{ResourceArn: aws.String(arn)})
	assertAPIErrorCode(t, err, "EntityNotFoundException")
}
