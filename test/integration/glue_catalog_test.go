//go:build integration

package integration

import (
	"context"
	"errors"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	smithyhttp "github.com/aws/smithy-go/transport/http"

	"github.com/aws/aws-sdk-go-v2/service/glue"
	"github.com/aws/aws-sdk-go-v2/service/glue/types"
)

// A request without a CatalogId means the catalog of the account, and the names
// of databases and tables are folded to lower case.
func TestGlue_AccountCatalogAndNameCase(t *testing.T) {
	client := newGlueClient(t)
	ctx := t.Context()
	suffix := uniqueSuffix()
	name, mixed := "folded-"+suffix, "Folded-"+suffix
	account := aws.String("000000000000")

	t.Cleanup(func() {
		_, _ = client.DeleteDatabase(context.Background(), &glue.DeleteDatabaseInput{Name: aws.String(name)})
	})

	if _, err := client.CreateDatabase(ctx, &glue.CreateDatabaseInput{DatabaseInput: &types.DatabaseInput{Name: aws.String(mixed)}}); err != nil {
		t.Fatal(err)
	}

	db, err := client.GetDatabase(ctx, &glue.GetDatabaseInput{CatalogId: account, Name: aws.String(strings.ToUpper(name))})
	if err != nil {
		t.Fatal(err)
	}

	if aws.ToString(db.Database.Name) != name || aws.ToString(db.Database.CatalogId) != *account {
		t.Errorf("database = %s in catalog %s, want %s in %s", aws.ToString(db.Database.Name), aws.ToString(db.Database.CatalogId), name, *account)
	}

	_, err = client.CreateDatabase(ctx, &glue.CreateDatabaseInput{CatalogId: account, DatabaseInput: &types.DatabaseInput{Name: aws.String(name)}})
	assertAPIErrorCode(t, err, "AlreadyExistsException")

	if _, err := client.CreateTable(ctx, &glue.CreateTableInput{
		CatalogId: account, DatabaseName: aws.String(mixed), TableInput: &types.TableInput{Name: aws.String("Orders")},
	}); err != nil {
		t.Fatal(err)
	}

	table, err := client.GetTable(ctx, &glue.GetTableInput{DatabaseName: aws.String(name), Name: aws.String("ORDERS")})
	if err != nil {
		t.Fatal(err)
	}

	if aws.ToString(table.Table.Name) != "orders" || aws.ToString(table.Table.DatabaseName) != name {
		t.Errorf("table = %s.%s, want %s.orders", aws.ToString(table.Table.DatabaseName), aws.ToString(table.Table.Name), name)
	}

	assertGlueTags(t, client, glueARN(*account, "table/"+mixed+"/Orders"), map[string]string{})
}

// An empty list is a member of the answer, not a missing one.
func TestGlue_EmptyLists(t *testing.T) {
	c := newGlueCatalog(t)

	databases, err := c.client.GetDatabases(t.Context(), &glue.GetDatabasesInput{CatalogId: c.id})
	if err != nil {
		t.Fatal(err)
	}

	c.createDatabases(t, "empty")

	tables, err := c.client.GetTables(t.Context(), &glue.GetTablesInput{CatalogId: c.id, DatabaseName: aws.String("empty")})
	if err != nil {
		t.Fatal(err)
	}

	if databases.DatabaseList == nil || tables.TableList == nil {
		t.Errorf("lists = %v and %v, want empty ones", databases.DatabaseList, tables.TableList)
	}
}

func TestGlue_UpdateDatabase(t *testing.T) {
	c := newGlueCatalog(t)
	ctx := t.Context()
	input := &types.DatabaseInput{
		Name:        aws.String("sales"),
		Description: aws.String("before"),
		CreateTableDefaultPermissions: []types.PrincipalPermissions{{
			Permissions: []types.Permission{types.PermissionAll},
			Principal:   &types.DataLakePrincipal{DataLakePrincipalIdentifier: aws.String("IAM_ALLOWED_PRINCIPALS")},
		}},
		FederatedDatabase: &types.FederatedDatabase{Identifier: aws.String("remote"), ConnectionName: aws.String("warehouse")},
	}
	c.createDatabase(t, input)

	before, err := c.database(t, "sales")
	if err != nil {
		t.Fatal(err)
	}

	if !reflect.DeepEqual(before.CreateTableDefaultPermissions, input.CreateTableDefaultPermissions) ||
		!reflect.DeepEqual(before.FederatedDatabase, input.FederatedDatabase) {
		t.Errorf("database = %+v, want the settings of %+v", before, input)
	}

	update := func(name string, input *types.DatabaseInput) error {
		_, err := c.client.UpdateDatabase(ctx, &glue.UpdateDatabaseInput{CatalogId: c.id, Name: aws.String(name), DatabaseInput: input})

		return err
	}

	if err := update("SALES", &types.DatabaseInput{Name: aws.String("sales"), Parameters: map[string]string{"owner": "data"}}); err != nil {
		t.Fatal(err)
	}

	after, err := c.database(t, "sales")
	if err != nil {
		t.Fatal(err)
	}

	// The input replaces the properties, so the description is gone.
	if after.Description != nil || after.CreateTableDefaultPermissions != nil || after.Parameters["owner"] != "data" ||
		!after.CreateTime.Equal(*before.CreateTime) {
		t.Errorf("database after UpdateDatabase = %+v, want only the parameters and the CreateTime of before", after)
	}

	assertAPIErrorCode(t, update("sales", &types.DatabaseInput{Name: aws.String("renamed")}), "InvalidInputException")
	assertAPIErrorCode(t, update("missing", &types.DatabaseInput{Name: aws.String("missing")}), "EntityNotFoundException")
}

// Settings of a table that kumo has no use for are still read back, as clients
// compare them with what they sent.
func TestGlue_TableSettingsReadBack(t *testing.T) {
	c := newGlueCatalog(t)
	c.createDatabases(t, "db")

	accessed := time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)
	input := &types.TableInput{
		Name:             aws.String("t"),
		LastAccessTime:   aws.Time(accessed),
		LastAnalyzedTime: aws.Time(accessed.Add(time.Hour)),
		ViewDefinition: &types.ViewDefinitionInput{
			IsProtected:     aws.Bool(true),
			RefreshSeconds:  aws.Int64(60),
			SubObjects:      []string{"arn:aws:glue:us-east-1:000000000000:table/db/base"},
			Representations: []types.ViewRepresentationInput{{Dialect: types.ViewDialectAthena, ViewOriginalText: aws.String("SELECT 1")}},
		},
		StorageDescriptor: &types.StorageDescriptor{
			AdditionalLocations: []string{"s3://bucket/more/"},
			SkewedInfo: &types.SkewedInfo{
				SkewedColumnNames:             []string{"id"},
				SkewedColumnValues:            []string{"1"},
				SkewedColumnValueLocationMaps: map[string]string{"1": "s3://bucket/one/"},
			},
			SchemaReference: &types.SchemaReference{
				SchemaId:            &types.SchemaId{RegistryName: aws.String("registry"), SchemaName: aws.String("schema")},
				SchemaVersionNumber: aws.Int64(2),
			},
		},
	}
	c.createTable(t, "db", input)

	got, err := c.table(t, "db", "t")
	if err != nil {
		t.Fatal(err)
	}

	if !aws.ToTime(got.LastAccessTime).Equal(accessed) || !aws.ToTime(got.LastAnalyzedTime).Equal(accessed.Add(time.Hour)) {
		t.Errorf("times = %v and %v, want %v and an hour later", got.LastAccessTime, got.LastAnalyzedTime, accessed)
	}

	if view := got.ViewDefinition; view == nil || !aws.ToBool(view.IsProtected) || aws.ToInt64(view.RefreshSeconds) != 60 ||
		!slices.Equal(view.SubObjects, input.ViewDefinition.SubObjects) || len(view.Representations) != 1 ||
		aws.ToString(view.Representations[0].ViewOriginalText) != "SELECT 1" {
		t.Errorf("ViewDefinition = %+v", got.ViewDefinition)
	}

	stored, sent := got.StorageDescriptor, input.StorageDescriptor
	if !slices.Equal(stored.AdditionalLocations, sent.AdditionalLocations) || !reflect.DeepEqual(stored.SkewedInfo, sent.SkewedInfo) ||
		!reflect.DeepEqual(stored.SchemaReference, sent.SchemaReference) {
		t.Errorf("StorageDescriptor = %+v, want %+v", stored, sent)
	}
}

func (c glueCatalog) updateTable(t *testing.T, database string, input *types.TableInput, versionID string, skipArchive bool) error {
	t.Helper()

	update := &glue.UpdateTableInput{
		CatalogId: c.id, DatabaseName: aws.String(database), TableInput: input, SkipArchive: aws.Bool(skipArchive),
	}
	if versionID != "" {
		update.VersionId = aws.String(versionID)
	}

	_, err := c.client.UpdateTable(t.Context(), update)

	return err
}

// versions returns the descriptions of the versions of a table by their ids, and
// the ids in the order the pages of that size answer them.
func (c glueCatalog) versions(t *testing.T, database, table string, pageSize int32) (ids []string, descriptions map[string]string) {
	t.Helper()

	descriptions = map[string]string{}
	pages := glue.NewGetTableVersionsPaginator(c.client, &glue.GetTableVersionsInput{
		CatalogId: c.id, DatabaseName: aws.String(database), TableName: aws.String(table), MaxResults: aws.Int32(pageSize),
	})

	for pages.HasMorePages() {
		out, err := pages.NextPage(t.Context())
		if err != nil {
			t.Fatal(err)
		}

		for _, version := range out.TableVersions {
			ids = append(ids, aws.ToString(version.VersionId))
			descriptions[aws.ToString(version.VersionId)] = aws.ToString(version.Table.Description)
		}
	}

	return ids, descriptions
}

// An engine such as Iceberg commits by updating the table only if its version is
// still the one it read.
func TestGlue_UpdateTableAndVersions(t *testing.T) {
	c := newGlueCatalog(t)
	ctx := t.Context()
	c.createDatabases(t, "db")

	described := func(description string) *types.TableInput {
		return &types.TableInput{Name: aws.String("T"), Description: aws.String(description)}
	}
	c.createTable(t, "db", described("zero"))

	created, err := c.table(t, "db", "t")
	if err != nil {
		t.Fatal(err)
	}

	if err := c.updateTable(t, "db", described("one"), "0", false); err != nil {
		t.Fatal(err)
	}

	assertAPIErrorCode(t, c.updateTable(t, "db", described("stale"), "0", false), "ConcurrentModificationException")

	got, err := c.table(t, "db", "t")
	if err != nil {
		t.Fatal(err)
	}

	if aws.ToString(got.Description) != "one" || aws.ToString(got.VersionId) != "1" || aws.ToString(got.Name) != "t" ||
		!got.CreateTime.Equal(*created.CreateTime) {
		t.Errorf("table = %s version %s of %v, want one version 1 of %v", aws.ToString(got.Description), aws.ToString(got.VersionId), got.CreateTime, created.CreateTime)
	}

	// Without an archive, what version 1 was is lost.
	if err := c.updateTable(t, "db", described("two"), "", true); err != nil {
		t.Fatal(err)
	}

	if err := c.updateTable(t, "db", described("three"), "2", false); err != nil {
		t.Fatal(err)
	}

	ids, descriptions := c.versions(t, "db", "t", 2)
	if want := []string{"3", "2", "0"}; !slices.Equal(ids, want) || descriptions["0"] != "zero" || descriptions["2"] != "two" {
		t.Errorf("versions = %q %v, want %q", ids, descriptions, want)
	}

	version := func(id string) (string, error) {
		input := &glue.GetTableVersionInput{CatalogId: c.id, DatabaseName: aws.String("db"), TableName: aws.String("t")}
		if id != "" {
			input.VersionId = aws.String(id)
		}

		out, err := c.client.GetTableVersion(ctx, input)
		if err != nil {
			return "", err
		}

		return aws.ToString(out.TableVersion.Table.Description), nil
	}

	for id, want := range map[string]string{"": "three", "0": "zero", "3": "three"} {
		if got, err := version(id); err != nil || got != want {
			t.Errorf("GetTableVersion %q = %q, %v, want %q", id, got, err, want)
		}
	}

	_, err = version("1")
	assertAPIErrorCode(t, err, "EntityNotFoundException")

	deleteVersion := func(id string) error {
		_, err := c.client.DeleteTableVersion(ctx, &glue.DeleteTableVersionInput{
			CatalogId: c.id, DatabaseName: aws.String("db"), TableName: aws.String("t"), VersionId: aws.String(id),
		})

		return err
	}
	assertAPIErrorCode(t, deleteVersion("3"), "InvalidInputException")

	if err := deleteVersion("0"); err != nil {
		t.Fatal(err)
	}

	assertAPIErrorCode(t, deleteVersion("0"), "EntityNotFoundException")

	batch, err := c.client.BatchDeleteTableVersion(ctx, &glue.BatchDeleteTableVersionInput{
		CatalogId: c.id, DatabaseName: aws.String("db"), TableName: aws.String("t"), VersionIds: []string{"9", "2"},
	})
	if err != nil {
		t.Fatal(err)
	}

	if len(batch.Errors) != 1 || aws.ToString(batch.Errors[0].VersionId) != "9" ||
		aws.ToString(batch.Errors[0].ErrorDetail.ErrorCode) != "EntityNotFoundException" {
		t.Errorf("BatchDeleteTableVersion errors = %+v, want one for version 9", batch.Errors)
	}

	if ids, _ := c.versions(t, "db", "t", 100); !slices.Equal(ids, []string{"3"}) {
		t.Errorf("versions = %q, want only the current one", ids)
	}

	// A table created again under the name has no versions of the old one.
	if err := c.updateTable(t, "db", described("four"), "", false); err != nil {
		t.Fatal(err)
	}

	if err := c.deleteTable(t, "db", "t"); err != nil {
		t.Fatal(err)
	}

	assertAPIErrorCode(t, c.updateTable(t, "db", described("gone"), "", false), "EntityNotFoundException")
	c.createTable(t, "db", described("again"))

	if ids, _ := c.versions(t, "db", "t", 100); !slices.Equal(ids, []string{"0"}) {
		t.Errorf("versions of the table created again = %q, want 0", ids)
	}
}

func TestGlue_BatchDeleteTable(t *testing.T) {
	c := newGlueCatalog(t)
	c.createDatabases(t, "db")
	c.createTables(t, "db", "a", "b", "c")

	deleteTables := func(names ...string) (*glue.BatchDeleteTableOutput, error) {
		return c.client.BatchDeleteTable(t.Context(), &glue.BatchDeleteTableInput{
			CatalogId: c.id, DatabaseName: aws.String("db"), TablesToDelete: names,
		})
	}

	out, err := deleteTables("a", "missing", "b")
	if err != nil {
		t.Fatal(err)
	}

	if len(out.Errors) != 1 || aws.ToString(out.Errors[0].TableName) != "missing" ||
		aws.ToString(out.Errors[0].ErrorDetail.ErrorCode) != "EntityNotFoundException" {
		t.Errorf("BatchDeleteTable errors = %+v, want one for missing", out.Errors)
	}

	if names := c.tableNames(t, "db"); !slices.Equal(names, []string{"c"}) {
		t.Errorf("tables = %q, want c", names)
	}

	_, err = deleteTables(slices.Repeat([]string{"c"}, 101)...)
	assertAPIErrorCode(t, err, "InvalidInputException")

	if names := c.tableNames(t, "db"); !slices.Equal(names, []string{"c"}) {
		t.Errorf("tables after a batch that is too long = %q, want c", names)
	}
}

// Terraform reads the indexes of every table it manages.
func TestGlue_PartitionIndexes(t *testing.T) {
	c := newGlueCatalog(t)
	ctx := t.Context()
	c.createDatabases(t, "db")

	index := func(name string, keys ...string) *types.PartitionIndex {
		return &types.PartitionIndex{IndexName: aws.String(name), Keys: keys}
	}
	table := &types.TableInput{
		Name: aws.String("t"),
		PartitionKeys: []types.Column{
			{Name: aws.String("day"), Type: aws.String("date")},
			{Name: aws.String("shard"), Type: aws.String("int")},
			{Name: aws.String("flag"), Type: aws.String("boolean")},
			{Name: aws.String("region"), Type: aws.String("string")},
			{Name: aws.String("seq"), Type: aws.String("bigint")},
		},
	}
	createTable := func(indexes ...types.PartitionIndex) error {
		_, err := c.client.CreateTable(ctx, &glue.CreateTableInput{
			CatalogId: c.id, DatabaseName: aws.String("db"), TableInput: table, PartitionIndexes: indexes,
		})

		return err
	}

	// A table with an index that cannot be is not created.
	assertAPIErrorCode(t, createTable(*index("bad", "flag")), "InvalidInputException")

	if err := createTable(*index("by_day", "day")); err != nil {
		t.Fatal(err)
	}

	create := func(i *types.PartitionIndex) error {
		_, err := c.client.CreatePartitionIndex(ctx, &glue.CreatePartitionIndexInput{
			CatalogId: c.id, DatabaseName: aws.String("db"), TableName: aws.String("t"), PartitionIndex: i,
		})

		return err
	}
	indexes := func() []types.PartitionIndexDescriptor {
		out, err := c.client.GetPartitionIndexes(ctx, &glue.GetPartitionIndexesInput{
			CatalogId: c.id, DatabaseName: aws.String("db"), TableName: aws.String("t"),
		})
		if err != nil {
			t.Fatal(err)
		}

		return out.PartitionIndexDescriptorList
	}

	assertAPIErrorCode(t, create(index("by_day", "shard")), "AlreadyExistsException")
	assertAPIErrorCode(t, create(index("unknown", "zone")), "InvalidInputException")

	// Strings, integers and dates can be indexed.
	for _, i := range []*types.PartitionIndex{index("by_shard", "shard", "region", "seq"), index("third", "shard")} {
		if err := create(i); err != nil {
			t.Fatal(err)
		}
	}

	assertAPIErrorCode(t, create(index("fourth", "day")), "ResourceNumberLimitExceededException")

	deleteIndex := func(name string) error {
		_, err := c.client.DeletePartitionIndex(ctx, &glue.DeletePartitionIndexInput{
			CatalogId: c.id, DatabaseName: aws.String("db"), TableName: aws.String("t"), IndexName: aws.String(name),
		})

		return err
	}
	if err := deleteIndex("third"); err != nil {
		t.Fatal(err)
	}

	assertAPIErrorCode(t, deleteIndex("third"), "EntityNotFoundException")

	key := func(name, kind string) types.KeySchemaElement {
		return types.KeySchemaElement{Name: aws.String(name), Type: aws.String(kind)}
	}
	want := []types.PartitionIndexDescriptor{
		{IndexName: aws.String("by_day"), IndexStatus: types.PartitionIndexStatusActive, Keys: []types.KeySchemaElement{key("day", "date")}},
		{IndexName: aws.String("by_shard"), IndexStatus: types.PartitionIndexStatusActive, Keys: []types.KeySchemaElement{key("shard", "int"), key("region", "string"), key("seq", "bigint")}},
	}
	if got := indexes(); !reflect.DeepEqual(got, want) {
		t.Errorf("indexes = %+v, want %+v", got, want)
	}

	// A table created again under the name has no indexes.
	if err := c.deleteTable(t, "db", "t"); err != nil {
		t.Fatal(err)
	}

	if err := createTable(); err != nil {
		t.Fatal(err)
	}

	if got := indexes(); got == nil || len(got) != 0 {
		t.Errorf("indexes of the table created again = %+v, want an empty list", got)
	}
}

// What AWS refuses is refused, with its error and HTTP 400.
func TestGlue_Refusals(t *testing.T) {
	c := newGlueCatalog(t)
	ctx := t.Context()
	c.createDatabases(t, "db")

	createDatabase := func(name string, tags map[string]string) error {
		_, err := c.client.CreateDatabase(ctx, &glue.CreateDatabaseInput{
			CatalogId: c.id, DatabaseInput: &types.DatabaseInput{Name: aws.String(name)}, Tags: tags,
		})

		return err
	}
	manyTags := map[string]string{}

	for i := range 51 {
		manyTags[strings.Repeat("k", i+1)] = "v"
	}

	assertAPIErrorCode(t, createDatabase(strings.Repeat("a", 256), nil), "InvalidInputException")
	assertAPIErrorCode(t, createDatabase("two\nlines", nil), "InvalidInputException")
	assertAPIErrorCode(t, createDatabase("tagged", manyTags), "InvalidInputException")

	database := glueARN(*c.id, "database/db")
	_, err := c.client.TagResource(ctx, &glue.TagResourceInput{ResourceArn: aws.String(database), TagsToAdd: manyTags})
	assertAPIErrorCode(t, err, "InvalidInputException")
	assertGlueTags(t, c.client, database, map[string]string{})

	for arn, code := range map[string]string{
		"garbage":                                "InvalidInputException",
		glueARN("000000000000", "crawler/never"): "EntityNotFoundException",
		"arn:aws:s3:::bucket":                    "InvalidInputException",
	} {
		_, err := c.client.GetTags(ctx, &glue.GetTagsInput{ResourceArn: aws.String(arn)})
		assertAPIErrorCode(t, err, code)
	}

	_, err = c.database(t, "missing")

	var response *smithyhttp.ResponseError
	if !errors.As(err, &response) || response.HTTPStatusCode() != http.StatusBadRequest {
		t.Errorf("GetDatabase of a missing database: %v, want HTTP 400", err)
	}
}
