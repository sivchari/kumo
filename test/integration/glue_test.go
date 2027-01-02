//go:build integration

package integration

import (
	"context"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/glue"
	"github.com/aws/aws-sdk-go-v2/service/glue/types"
	"github.com/sivchari/golden"
)

const glueRole = "arn:aws:iam::000000000000:role/GlueRole"

func newGlueClient(t *testing.T) *glue.Client {
	t.Helper()

	return glue.NewFromConfig(awsConfig(t), func(o *glue.Options) {
		o.BaseEndpoint = aws.String(testEndpoint())
	})
}

// glueCatalog is a catalog of a test, so that no other test adds to its lists
// and its databases and tables can have fixed names.
type glueCatalog struct {
	client *glue.Client
	id     *string
}

func newGlueCatalog(t *testing.T) glueCatalog {
	t.Helper()

	return glueCatalog{client: newGlueClient(t), id: aws.String(uniqueName("catalog"))}
}

// createDatabase creates the database and deletes it, with its tables, when the
// test ends. The context of the test is over by then.
func (c glueCatalog) createDatabase(t *testing.T, input *types.DatabaseInput) {
	t.Helper()

	_, err := c.client.CreateDatabase(t.Context(), &glue.CreateDatabaseInput{CatalogId: c.id, DatabaseInput: input})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = c.client.DeleteDatabase(context.Background(), &glue.DeleteDatabaseInput{CatalogId: c.id, Name: input.Name})
	})
}

func (c glueCatalog) createDatabases(t *testing.T, names ...string) {
	t.Helper()

	for _, name := range names {
		c.createDatabase(t, &types.DatabaseInput{Name: aws.String(name)})
	}
}

func (c glueCatalog) createTable(t *testing.T, database string, input *types.TableInput) {
	t.Helper()

	_, err := c.client.CreateTable(t.Context(), &glue.CreateTableInput{
		CatalogId: c.id, DatabaseName: aws.String(database), TableInput: input,
	})
	if err != nil {
		t.Fatal(err)
	}
}

func (c glueCatalog) createTables(t *testing.T, database string, names ...string) {
	t.Helper()

	for _, name := range names {
		c.createTable(t, database, &types.TableInput{Name: aws.String(name)})
	}
}

func (c glueCatalog) database(t *testing.T, name string) (*types.Database, error) {
	t.Helper()

	out, err := c.client.GetDatabase(t.Context(), &glue.GetDatabaseInput{CatalogId: c.id, Name: aws.String(name)})
	if err != nil {
		return nil, err
	}

	return out.Database, nil
}

func (c glueCatalog) table(t *testing.T, database, name string) (*types.Table, error) {
	t.Helper()

	out, err := c.client.GetTable(t.Context(), &glue.GetTableInput{
		CatalogId: c.id, DatabaseName: aws.String(database), Name: aws.String(name),
	})
	if err != nil {
		return nil, err
	}

	return out.Table, nil
}

func (c glueCatalog) tableList(t *testing.T, database string) []types.Table {
	t.Helper()

	out, err := c.client.GetTables(t.Context(), &glue.GetTablesInput{CatalogId: c.id, DatabaseName: aws.String(database)})
	if err != nil {
		t.Fatal(err)
	}

	return out.TableList
}

func (c glueCatalog) tableNames(t *testing.T, database string) []string {
	t.Helper()

	names := []string{}
	for _, table := range c.tableList(t, database) {
		names = append(names, aws.ToString(table.Name))
	}

	return names
}

func (c glueCatalog) deleteDatabase(t *testing.T, name string) error {
	t.Helper()

	_, err := c.client.DeleteDatabase(t.Context(), &glue.DeleteDatabaseInput{CatalogId: c.id, Name: aws.String(name)})

	return err
}

func (c glueCatalog) deleteTable(t *testing.T, database, name string) error {
	t.Helper()

	_, err := c.client.DeleteTable(t.Context(), &glue.DeleteTableInput{
		CatalogId: c.id, DatabaseName: aws.String(database), Name: aws.String(name),
	})

	return err
}

// assertGlueTimeSince checks that got is a time between start and now.
func assertGlueTimeSince(t *testing.T, field string, got *time.Time, start time.Time) {
	t.Helper()

	// The server may round a time to less than the client's clock tells.
	if got == nil || got.Before(start.Add(-time.Second)) || got.After(time.Now().Add(time.Second)) {
		t.Errorf("%s = %v, want a time since %v", field, got, start)
	}
}

func TestGlue_Database(t *testing.T) {
	c := newGlueCatalog(t)
	start := time.Now()
	input := &types.DatabaseInput{
		Name:        aws.String("sales"),
		Description: aws.String("sales data"),
		LocationUri: aws.String("s3://bucket/sales/"),
		Parameters:  map[string]string{"owner": "data"},
	}

	c.createDatabase(t, input)

	got, err := c.database(t, "sales")
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("CatalogId", "CreateTime")).Assert(t.Name(), got)
	assertGlueTimeSince(t, "CreateTime", got.CreateTime, start)

	if aws.ToString(got.CatalogId) != *c.id {
		t.Errorf("CatalogId = %q, want %q", aws.ToString(got.CatalogId), *c.id)
	}

	list, err := c.client.GetDatabases(t.Context(), &glue.GetDatabasesInput{CatalogId: c.id})
	if err != nil {
		t.Fatal(err)
	}

	if want := []types.Database{*got}; !reflect.DeepEqual(list.DatabaseList, want) {
		t.Errorf("GetDatabases = %+v, want the database of GetDatabase", list.DatabaseList)
	}

	_, err = c.client.CreateDatabase(t.Context(), &glue.CreateDatabaseInput{CatalogId: c.id, DatabaseInput: input})
	assertAPIErrorCode(t, err, "AlreadyExistsException")

	// The tables go with their database, and one created again has none.
	c.createTables(t, "sales", "orders")

	if err := c.deleteDatabase(t, "sales"); err != nil {
		t.Fatal(err)
	}

	_, err = c.database(t, "sales")
	assertAPIErrorCode(t, err, "EntityNotFoundException")
	assertAPIErrorCode(t, c.deleteDatabase(t, "sales"), "EntityNotFoundException")

	c.createDatabases(t, "sales")

	if names := c.tableNames(t, "sales"); len(names) != 0 {
		t.Errorf("tables of the database created again = %q, want none", names)
	}
}

// glueTableInput returns a table with every setting of it that kumo keeps.
func glueTableInput(name string) *types.TableInput {
	return &types.TableInput{
		Name:             aws.String(name),
		Description:      aws.String("orders by day"),
		Owner:            aws.String("data"),
		Retention:        30,
		TableType:        aws.String("EXTERNAL_TABLE"),
		ViewOriginalText: aws.String("SELECT 1"),
		ViewExpandedText: aws.String("SELECT 1 AS one"),
		Parameters:       map[string]string{"table_type": "ICEBERG", "metadata_location": "s3://bucket/m.json"},
		PartitionKeys: []types.Column{
			{Name: aws.String("day"), Type: aws.String("date"), Comment: aws.String("order day")},
			{Name: aws.String("region"), Type: aws.String("string")},
		},
		StorageDescriptor: &types.StorageDescriptor{
			Columns: []types.Column{
				{
					Name: aws.String("id"), Type: aws.String("bigint"), Comment: aws.String("key"),
					Parameters: map[string]string{"iceberg.field.id": "1"},
				},
				{Name: aws.String("total"), Type: aws.String("decimal(10,2)")},
			},
			Location:        aws.String("s3://bucket/sales/orders/"),
			InputFormat:     aws.String("org.apache.hadoop.mapred.TextInputFormat"),
			OutputFormat:    aws.String("org.apache.hadoop.hive.ql.io.HiveIgnoreKeyTextOutputFormat"),
			Compressed:      true,
			NumberOfBuckets: 4,
			SerdeInfo: &types.SerDeInfo{
				Name:                 aws.String("csv"),
				SerializationLibrary: aws.String("org.apache.hadoop.hive.serde2.OpenCSVSerde"),
				Parameters:           map[string]string{"separatorChar": ","},
			},
			BucketColumns:          []string{"id"},
			SortColumns:            []types.Order{{Column: aws.String("id"), SortOrder: 1}},
			Parameters:             map[string]string{"classification": "csv"},
			StoredAsSubDirectories: true,
		},
	}
}

func TestGlue_Table(t *testing.T) {
	c := newGlueCatalog(t)
	c.createDatabases(t, "sales", "other")
	c.createTables(t, "other", "elsewhere")

	start := time.Now()
	input := glueTableInput("orders")
	c.createTable(t, "sales", input)
	c.createTables(t, "sales", "users")

	got, err := c.table(t, "sales", "orders")
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("CatalogId", "CreateTime", "UpdateTime"), golden.WithIgnoreOrder(false)).
		Assert(t.Name(), got)
	assertGlueTimeSince(t, "CreateTime", got.CreateTime, start)
	assertGlueTimeSince(t, "UpdateTime", got.UpdateTime, start)

	if aws.ToString(got.CatalogId) != *c.id {
		t.Errorf("CatalogId = %q, want %q", aws.ToString(got.CatalogId), *c.id)
	}

	if list := c.tableList(t, "sales"); len(list) != 2 || !reflect.DeepEqual(list[0], *got) {
		t.Errorf("GetTables = %+v, want first the table of GetTable", list)
	}

	_, err = c.client.CreateTable(t.Context(), &glue.CreateTableInput{
		CatalogId: c.id, DatabaseName: aws.String("sales"), TableInput: input,
	})
	assertAPIErrorCode(t, err, "AlreadyExistsException")

	_, err = c.client.CreateTable(t.Context(), &glue.CreateTableInput{
		CatalogId: c.id, DatabaseName: aws.String("missing"), TableInput: input,
	})
	assertAPIErrorCode(t, err, "EntityNotFoundException")

	if err := c.deleteTable(t, "sales", "orders"); err != nil {
		t.Fatal(err)
	}

	_, err = c.table(t, "sales", "orders")
	assertAPIErrorCode(t, err, "EntityNotFoundException")
	assertAPIErrorCode(t, c.deleteTable(t, "sales", "orders"), "EntityNotFoundException")

	if names := c.tableNames(t, "sales"); !slices.Equal(names, []string{"users"}) {
		t.Errorf("tables after the delete = %q, want users", names)
	}
}

// Two catalogs can each have a database and a table of the same name.
func TestGlue_CatalogsAreSeparate(t *testing.T) {
	first, second := newGlueCatalog(t), newGlueCatalog(t)

	for _, c := range []glueCatalog{first, second} {
		c.createDatabase(t, &types.DatabaseInput{Name: aws.String("db"), Description: c.id})
		c.createTable(t, "db", &types.TableInput{Name: aws.String("t"), Description: c.id})
	}

	first.createDatabases(t, "only_first")
	first.createTables(t, "db", "only_first")

	list, err := second.client.GetDatabases(t.Context(), &glue.GetDatabasesInput{CatalogId: second.id})
	if err != nil {
		t.Fatal(err)
	}

	if len(list.DatabaseList) != 1 {
		t.Errorf("databases of the second catalog = %+v, want one", list.DatabaseList)
	}

	database, err := second.database(t, "db")
	if err != nil {
		t.Fatal(err)
	}

	table, err := second.table(t, "db", "t")
	if err != nil {
		t.Fatal(err)
	}

	if got := aws.ToString(database.Description); got != *second.id {
		t.Errorf("database of the second catalog is that of %q", got)
	}

	if got := aws.ToString(table.Description); got != *second.id {
		t.Errorf("table of the second catalog is that of %q", got)
	}

	if names := second.tableNames(t, "db"); !slices.Equal(names, []string{"t"}) {
		t.Errorf("tables of the second catalog = %q, want t", names)
	}

	if err := second.deleteTable(t, "db", "t"); err != nil {
		t.Fatal(err)
	}

	if names := first.tableNames(t, "db"); !slices.Equal(names, []string{"only_first", "t"}) {
		t.Errorf("tables of the first catalog = %q, want only_first and t", names)
	}

	if err := second.deleteDatabase(t, "db"); err != nil {
		t.Fatal(err)
	}

	if names := first.tableNames(t, "db"); !slices.Equal(names, []string{"only_first", "t"}) {
		t.Errorf("tables of the first catalog = %q after the other database went", names)
	}
}

// A "/" in a name does not join it with another one.
func TestGlue_NamesWithSlash(t *testing.T) {
	c := newGlueCatalog(t)
	c.createDatabases(t, "sales", "sales/eu")
	c.createTables(t, "sales", "eu/t")
	c.createTables(t, "sales/eu", "t")

	if names := c.tableNames(t, "sales"); !slices.Equal(names, []string{"eu/t"}) {
		t.Errorf("tables of sales = %q, want eu/t", names)
	}

	if err := c.deleteDatabase(t, "sales"); err != nil {
		t.Fatal(err)
	}

	if names := c.tableNames(t, "sales/eu"); !slices.Equal(names, []string{"t"}) {
		t.Errorf("tables of sales/eu = %q, want t", names)
	}
}

func TestGlue_Jobs(t *testing.T) {
	client := newGlueClient(t)
	ctx := t.Context()
	name := uniqueName("job")
	create := &glue.CreateJobInput{
		Name: aws.String(name), Role: aws.String(glueRole),
		Command:           &types.JobCommand{Name: aws.String("glueetl"), ScriptLocation: aws.String("s3://bucket/etl.py")},
		ExecutionProperty: &types.ExecutionProperty{MaxConcurrentRuns: 2},
	}
	start := func() (string, error) {
		out, err := client.StartJobRun(ctx, &glue.StartJobRunInput{JobName: aws.String(name)})
		if err != nil {
			return "", err
		}

		return aws.ToString(out.JobRunId), nil
	}

	_, err := start()
	assertAPIErrorCode(t, err, "EntityNotFoundException")

	created, err := client.CreateJob(ctx, create)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteJob(context.Background(), &glue.DeleteJobInput{JobName: aws.String(name)})
	})

	if got := aws.ToString(created.Name); got != name {
		t.Errorf("CreateJob = %q, want %q", got, name)
	}

	_, err = client.CreateJob(ctx, create)
	assertAPIErrorCode(t, err, "AlreadyExistsException")

	first, err := start()
	if err != nil {
		t.Fatal(err)
	}

	second, err := start()
	if err != nil {
		t.Fatal(err)
	}

	if first == "" || first == second {
		t.Errorf("ids of two runs = %q and %q, want two ids", first, second)
	}

	deleted, err := client.DeleteJob(ctx, &glue.DeleteJobInput{JobName: aws.String(name)})
	if err != nil {
		t.Fatal(err)
	}

	if got := aws.ToString(deleted.JobName); got != name {
		t.Errorf("DeleteJob = %q, want %q", got, name)
	}

	_, err = start()
	assertAPIErrorCode(t, err, "EntityNotFoundException")
}

func TestGlue_CreateRefusals(t *testing.T) {
	c := newGlueCatalog(t)
	ctx := t.Context()
	c.createDatabases(t, "db")

	refusals := map[string]func() error{
		"database without a name": func() error {
			_, err := c.client.CreateDatabase(ctx, &glue.CreateDatabaseInput{
				CatalogId: c.id, DatabaseInput: &types.DatabaseInput{Name: aws.String("")},
			})

			return err
		},
		"table without a name": func() error {
			_, err := c.client.CreateTable(ctx, &glue.CreateTableInput{
				CatalogId: c.id, DatabaseName: aws.String("db"), TableInput: &types.TableInput{Name: aws.String("")},
			})

			return err
		},
		"job without a name": func() error {
			_, err := c.client.CreateJob(ctx, &glue.CreateJobInput{
				Name: aws.String(""), Role: aws.String(glueRole), Command: &types.JobCommand{},
			})

			return err
		},
		"job without a role": func() error {
			_, err := c.client.CreateJob(ctx, &glue.CreateJobInput{
				Name: aws.String(uniqueName("job")), Role: aws.String(""), Command: &types.JobCommand{},
			})

			return err
		},
	}

	for name, refuse := range refusals {
		t.Run(name, func(t *testing.T) {
			assertAPIErrorCode(t, refuse(), "InvalidInputException")
		})
	}
}

// An operation kumo lacks must not look as if it had been done.
func TestGlue_UnknownOperation(t *testing.T) {
	request, err := http.NewRequestWithContext(t.Context(), http.MethodPost, testEndpoint(), strings.NewReader(`{}`))
	if err != nil {
		t.Fatal(err)
	}

	request.Header.Set("Content-Type", "application/x-amz-json-1.1")
	request.Header.Set("X-Amz-Target", "AWSGlue.NoSuchOperation")

	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}

	defer func() { _ = response.Body.Close() }()

	if response.StatusCode != http.StatusBadRequest {
		t.Errorf("status = %d, want %d", response.StatusCode, http.StatusBadRequest)
	}
}
