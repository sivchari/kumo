//go:build integration

package integration

import (
	"context"
	"maps"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/glue"
	"github.com/aws/aws-sdk-go-v2/service/glue/types"
)

func glueARN(account, resource string) string {
	return "arn:aws:glue:us-east-1:" + account + ":" + resource
}

// assertGlueTags checks the tags of the resource, or that it does not exist when
// want is nil.
func assertGlueTags(t *testing.T, client *glue.Client, arn string, want map[string]string) {
	t.Helper()

	out, err := client.GetTags(t.Context(), &glue.GetTagsInput{ResourceArn: aws.String(arn)})

	if want == nil {
		assertAPIErrorCode(t, err, "EntityNotFoundException")

		return
	}

	if err != nil {
		t.Errorf("GetTags(%s): %v", arn, err)

		return
	}

	// A resource without tags has an empty map, not none.
	if out.Tags == nil || !maps.Equal(out.Tags, want) {
		t.Errorf("GetTags(%s) = %v, want %v", arn, out.Tags, want)
	}
}

func tagGlueResource(t *testing.T, client *glue.Client, arn string, tags map[string]string) {
	t.Helper()

	if _, err := client.TagResource(t.Context(), &glue.TagResourceInput{
		ResourceArn: aws.String(arn), TagsToAdd: tags,
	}); err != nil {
		t.Fatal(err)
	}
}

func TestGlue_Tags(t *testing.T) {
	client := newGlueClient(t)
	ctx := t.Context()
	db, job := uniqueName("tagged"), uniqueName("tagged-job")
	database := glueARN("000000000000", "database/"+db)
	table := glueARN("000000000000", "table/"+db+"/t")
	jobARN := glueARN("000000000000", "job/"+job)
	createDatabase := func(tags map[string]string) {
		if _, err := client.CreateDatabase(ctx, &glue.CreateDatabaseInput{
			DatabaseInput: &types.DatabaseInput{Name: aws.String(db)}, Tags: tags,
		}); err != nil {
			t.Fatal(err)
		}
	}
	createTable := func() {
		if _, err := client.CreateTable(ctx, &glue.CreateTableInput{
			DatabaseName: aws.String(db), TableInput: &types.TableInput{Name: aws.String("t")},
		}); err != nil {
			t.Fatal(err)
		}
	}
	createJob := func(tags map[string]string) {
		if _, err := client.CreateJob(ctx, &glue.CreateJobInput{
			Name: aws.String(job), Role: aws.String(glueRole),
			Command: &types.JobCommand{Name: aws.String("glueetl")}, Tags: tags,
		}); err != nil {
			t.Fatal(err)
		}
	}
	deleteJob := func() {
		if _, err := client.DeleteJob(ctx, &glue.DeleteJobInput{JobName: aws.String(job)}); err != nil {
			t.Fatal(err)
		}
	}

	t.Cleanup(func() {
		_, _ = client.DeleteDatabase(context.Background(), &glue.DeleteDatabaseInput{Name: aws.String(db)})
		_, _ = client.DeleteJob(context.Background(), &glue.DeleteJobInput{JobName: aws.String(job)})
	})

	for _, arn := range []string{database, table, jobARN} {
		assertGlueTags(t, client, arn, nil)
		_, err := client.TagResource(ctx, &glue.TagResourceInput{ResourceArn: aws.String(arn), TagsToAdd: map[string]string{"a": "b"}})
		assertAPIErrorCode(t, err, "EntityNotFoundException")
		_, err = client.UntagResource(ctx, &glue.UntagResourceInput{ResourceArn: aws.String(arn), TagsToRemove: []string{"a"}})
		assertAPIErrorCode(t, err, "EntityNotFoundException")
	}

	createDatabase(map[string]string{"env": "test", "team": "data"})
	createTable()
	createJob(map[string]string{"team": "etl"})

	assertGlueTags(t, client, database, map[string]string{"env": "test", "team": "data"})
	assertGlueTags(t, client, table, map[string]string{})
	assertGlueTags(t, client, jobARN, map[string]string{"team": "etl"})

	tagGlueResource(t, client, database, map[string]string{"env": "prod", "owner": "me"})
	assertGlueTags(t, client, database, map[string]string{"env": "prod", "team": "data", "owner": "me"})

	if _, err := client.UntagResource(ctx, &glue.UntagResourceInput{
		ResourceArn: aws.String(database), TagsToRemove: []string{"team", "absent"},
	}); err != nil {
		t.Fatal(err)
	}

	assertGlueTags(t, client, database, map[string]string{"env": "prod", "owner": "me"})

	// A resource created again under the name starts without the tags.
	tagGlueResource(t, client, table, map[string]string{"a": "b"})

	if _, err := client.DeleteTable(ctx, &glue.DeleteTableInput{DatabaseName: aws.String(db), Name: aws.String("t")}); err != nil {
		t.Fatal(err)
	}

	createTable()
	assertGlueTags(t, client, table, map[string]string{})
	tagGlueResource(t, client, table, map[string]string{"a": "b"})

	if _, err := client.DeleteDatabase(ctx, &glue.DeleteDatabaseInput{Name: aws.String(db)}); err != nil {
		t.Fatal(err)
	}

	createDatabase(nil)
	createTable()
	assertGlueTags(t, client, database, map[string]string{})
	assertGlueTags(t, client, table, map[string]string{})

	deleteJob()
	createJob(nil)
	assertGlueTags(t, client, jobARN, map[string]string{})
}

// An ARN can name an account other than the catalog a database is in: clients
// write any, and Terraform writes its own whatever the catalog_id is. It means
// the catalog of that account, else the default one, else the only one that has
// the database.
func TestGlue_TagsByCatalog(t *testing.T) {
	client := newGlueClient(t)
	ctx := t.Context()
	db := uniqueName("catalog-tags")
	first, second, third := uniqueSuffix(), uniqueSuffix(), uniqueSuffix()
	create := func(catalog *string, tag string) {
		if _, err := client.CreateDatabase(ctx, &glue.CreateDatabaseInput{
			CatalogId: catalog, DatabaseInput: &types.DatabaseInput{Name: aws.String(db)},
			Tags: map[string]string{"catalog": tag},
		}); err != nil {
			t.Fatal(err)
		}

		t.Cleanup(func() {
			_, _ = client.DeleteDatabase(context.Background(), &glue.DeleteDatabaseInput{CatalogId: catalog, Name: aws.String(db)})
		})

		if _, err := client.CreateTable(ctx, &glue.CreateTableInput{
			CatalogId: catalog, DatabaseName: aws.String(db), TableInput: &types.TableInput{Name: aws.String("t")},
		}); err != nil {
			t.Fatal(err)
		}
	}
	reaches := func(account, catalog string) {
		want := map[string]string{"catalog": catalog}

		var tableWant map[string]string
		if catalog != "" {
			tableWant = map[string]string{"table": catalog}
		} else {
			want = nil
		}

		assertGlueTags(t, client, glueARN(account, "database/"+db), want)
		assertGlueTags(t, client, glueARN(account, "table/"+db+"/t"), tableWant)
	}
	tagTable := func(account, catalog string) {
		tagGlueResource(t, client, glueARN(account, "table/"+db+"/t"), map[string]string{"table": catalog})
	}

	create(aws.String(first), "first")
	tagTable(first, "first")
	// The only catalog with the database, whatever the account.
	reaches(third, "first")

	create(aws.String(second), "second")
	tagTable(second, "second")
	// Not one of several.
	reaches(third, "")
	reaches(second, "second")

	create(nil, "default")
	tagTable(third, "default")
	// The catalog of the account, else the default one.
	reaches(first, "first")
	reaches(second, "second")
	reaches(third, "default")

	// What is written under an account reaches the same catalog.
	tagGlueResource(t, client, glueARN(second, "database/"+db), map[string]string{"catalog": "second again"})
	assertGlueTags(t, client, glueARN(second, "database/"+db), map[string]string{"catalog": "second again"})
	assertGlueTags(t, client, glueARN(third, "database/"+db), map[string]string{"catalog": "default"})
}
