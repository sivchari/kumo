//go:build integration

package integration

import (
	"context"
	"reflect"
	"slices"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/glue"
	"github.com/aws/aws-sdk-go-v2/service/glue/types"
)

// glueDescribed returns a table of that name with a description and a location,
// to tell a target from a link.
func glueDescribed(name, description string) *types.TableInput {
	return &types.TableInput{
		Name:              aws.String(name),
		Description:       aws.String(description),
		StorageDescriptor: &types.StorageDescriptor{Location: aws.String("s3://bucket/" + name + "/")},
	}
}

// assertGlueTable checks where a table that was asked for is said to be, and its
// description.
func assertGlueTable(t *testing.T, c glueCatalog, database, name, wantDatabase, wantDescription string) {
	t.Helper()

	got, err := c.table(t, database, name)
	if err != nil {
		t.Errorf("GetTable(%s.%s): %v", database, name, err)

		return
	}

	if aws.ToString(got.DatabaseName) != wantDatabase || aws.ToString(got.Description) != wantDescription {
		t.Errorf("GetTable(%s.%s) = %q in %s, want %q in %s", database, name,
			aws.ToString(got.Description), aws.ToString(got.DatabaseName), wantDescription, wantDatabase)
	}
}

// A database resource link stands for the tables of its target, which may be in
// another catalog, and has properties and a life of its own.
func TestGlue_DatabaseResourceLink(t *testing.T) {
	producer, consumer := newGlueCatalog(t), newGlueCatalog(t)
	ctx := t.Context()
	producer.createDatabases(t, "shared")
	producer.createTable(t, "shared", glueDescribed("t", "first"))

	target := &types.DatabaseIdentifier{CatalogId: producer.id, DatabaseName: aws.String("shared")}
	consumer.createDatabase(t, &types.DatabaseInput{Name: aws.String("link"), TargetDatabase: target})

	link, err := consumer.database(t, "link")
	if err != nil {
		t.Fatal(err)
	}

	if !reflect.DeepEqual(link.TargetDatabase, target) || aws.ToString(link.CatalogId) != *consumer.id {
		t.Errorf("link = %+v, want one to %+v", link, target)
	}

	assertGlueTable(t, consumer, "link", "t", "shared", "first")

	consumer.createTable(t, "link", glueDescribed("u", "made through the link"))
	assertGlueTable(t, producer, "shared", "u", "shared", "made through the link")

	if err := consumer.updateTable(t, "link", glueDescribed("t", "second"), "", false); err != nil {
		t.Fatal(err)
	}

	assertGlueTable(t, producer, "shared", "t", "shared", "second")

	if names := consumer.tableNames(t, "link"); !slices.Equal(names, []string{"t", "u"}) {
		t.Errorf("tables of the link = %q, want t and u", names)
	}

	if ids, _ := consumer.versions(t, "link", "t", 100); !slices.Equal(ids, []string{"1", "0"}) {
		t.Errorf("versions through the link = %q, want 1 and 0", ids)
	}

	if err := consumer.deleteTable(t, "link", "u"); err != nil {
		t.Fatal(err)
	}

	if names := producer.tableNames(t, "shared"); !slices.Equal(names, []string{"t"}) {
		t.Errorf("tables of the target = %q, want t", names)
	}

	update := func(input *types.DatabaseInput) error {
		_, err := consumer.client.UpdateDatabase(ctx, &glue.UpdateDatabaseInput{CatalogId: consumer.id, Name: aws.String("link"), DatabaseInput: input})

		return err
	}
	if err := update(&types.DatabaseInput{Name: aws.String("link"), Description: aws.String("of the target")}); err != nil {
		t.Fatal(err)
	}

	shared, err := producer.database(t, "shared")
	if err != nil {
		t.Fatal(err)
	}

	if aws.ToString(shared.Name) != "shared" || aws.ToString(shared.Description) != "of the target" {
		t.Errorf("target = %s %q, want shared with the description", aws.ToString(shared.Name), aws.ToString(shared.Description))
	}

	assertAPIErrorCode(t, update(&types.DatabaseInput{
		Name: aws.String("link"), TargetDatabase: &types.DatabaseIdentifier{DatabaseName: aws.String("other")},
	}), "InvalidInputException")

	if err := consumer.deleteDatabase(t, "link"); err != nil {
		t.Fatal(err)
	}

	assertGlueTable(t, producer, "shared", "t", "shared", "second")

	// A link can be made before its target, and leads nowhere until then.
	consumer.createDatabase(t, &types.DatabaseInput{Name: aws.String("dangling"), TargetDatabase: &types.DatabaseIdentifier{DatabaseName: aws.String("not-yet")}})
	_, err = consumer.client.GetTables(ctx, &glue.GetTablesInput{CatalogId: consumer.id, DatabaseName: aws.String("dangling")})
	assertAPIErrorCode(t, err, "EntityNotFoundException")
}

func TestGlue_TableResourceLink(t *testing.T) {
	c := newGlueCatalog(t)
	ctx := context.Background()
	c.createDatabases(t, "shared", "local")
	c.createTable(t, "shared", glueDescribed("t", "first"))

	target := &types.TableIdentifier{CatalogId: c.id, DatabaseName: aws.String("shared"), Name: aws.String("t")}
	c.createTable(t, "local", &types.TableInput{Name: aws.String("link"), TargetTable: target})

	// The link answers what its target is, under its own names.
	got, err := c.table(t, "local", "link")
	if err != nil {
		t.Fatal(err)
	}

	if aws.ToString(got.Name) != "link" || aws.ToString(got.DatabaseName) != "local" || !reflect.DeepEqual(got.TargetTable, target) ||
		got.StorageDescriptor == nil || aws.ToString(got.StorageDescriptor.Location) != "s3://bucket/t/" {
		t.Errorf("GetTable of the link = %+v", got)
	}

	if list := c.tableList(t, "local"); len(list) != 1 || !reflect.DeepEqual(list[0], *got) {
		t.Errorf("GetTables = %+v, want what GetTable answers", list)
	}

	if err := c.updateTable(t, "local", glueDescribed("link", "second"), "0", false); err != nil {
		t.Fatal(err)
	}

	assertGlueTable(t, c, "shared", "t", "shared", "second")
	assertGlueTable(t, c, "local", "link", "local", "second")

	// Only one link is followed: through a database link to local, the table
	// link is itself, and cannot be updated.
	c.createDatabase(t, &types.DatabaseInput{Name: aws.String("via"), TargetDatabase: &types.DatabaseIdentifier{CatalogId: c.id, DatabaseName: aws.String("local")}})
	assertGlueTable(t, c, "via", "link", "local", "")
	assertAPIErrorCode(t, c.updateTable(t, "via", glueDescribed("link", "third"), "", false), "InvalidInputException")

	_, err = c.client.CreateTable(ctx, &glue.CreateTableInput{
		CatalogId: c.id, DatabaseName: aws.String("via"), TableInput: &types.TableInput{Name: aws.String("second-link"), TargetTable: target},
	})
	assertAPIErrorCode(t, err, "InvalidInputException")

	if err := c.deleteTable(t, "local", "link"); err != nil {
		t.Fatal(err)
	}

	assertGlueTable(t, c, "shared", "t", "shared", "second")

	// A link to a table that is gone is still listed, and not found.
	c.createTable(t, "local", &types.TableInput{Name: aws.String("link"), TargetTable: target})

	if err := c.deleteTable(t, "shared", "t"); err != nil {
		t.Fatal(err)
	}

	_, err = c.table(t, "local", "link")
	assertAPIErrorCode(t, err, "EntityNotFoundException")

	if names := c.tableNames(t, "local"); !slices.Equal(names, []string{"link"}) {
		t.Errorf("tables = %q, want the link", names)
	}
}
