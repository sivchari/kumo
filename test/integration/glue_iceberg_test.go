//go:build integration

package integration

import (
	"context"
	"encoding/json"
	"io"
	"maps"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/glue"
	"github.com/aws/aws-sdk-go-v2/service/glue/document"
	"github.com/aws/aws-sdk-go-v2/service/glue/types"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/sivchari/golden"
)

// newGlueBucket creates a bucket for the data of a test and returns its name and
// a reader of the JSON objects in it.
func newGlueBucket(t *testing.T) (string, func(uri string) any) {
	t.Helper()

	client := s3.NewFromConfig(awsConfig(t), func(o *s3.Options) {
		o.BaseEndpoint = aws.String(testEndpoint())
		o.UsePathStyle = true
	})
	bucket := uniqueName("iceberg")

	if _, err := client.CreateBucket(t.Context(), &s3.CreateBucketInput{Bucket: aws.String(bucket)}); err != nil {
		t.Fatal(err)
	}

	var keys []string

	t.Cleanup(func() {
		for _, key := range keys {
			_, _ = client.DeleteObject(context.Background(), &s3.DeleteObjectInput{Bucket: aws.String(bucket), Key: aws.String(key)})
		}

		_, _ = client.DeleteBucket(context.Background(), &s3.DeleteBucketInput{Bucket: aws.String(bucket)})
	})

	return bucket, func(uri string) any {
		t.Helper()

		key, ok := strings.CutPrefix(uri, "s3://"+bucket+"/")
		if !ok {
			t.Fatalf("%q is not in bucket %s", uri, bucket)
		}

		keys = append(keys, key)

		out, err := client.GetObject(t.Context(), &s3.GetObjectInput{Bucket: aws.String(bucket), Key: aws.String(key)})
		if err != nil {
			t.Fatal(err)
		}
		defer out.Body.Close()

		data, err := io.ReadAll(out.Body)
		if err != nil {
			t.Fatal(err)
		}

		var value any
		if err := json.Unmarshal(data, &value); err != nil {
			t.Fatal(err)
		}

		return value
	}
}

// icebergTable returns the columns of a table and its metadata file, without
// what differs from run to run.
func icebergTable(t *testing.T, c glueCatalog, name, bucket string, read func(string) any) map[string]any {
	t.Helper()

	table, err := c.table(t, "db", name)
	if err != nil {
		t.Fatal(err)
	}

	location := table.Parameters["metadata_location"]
	if !strings.HasPrefix(location, "s3://"+bucket+"/"+name+"/metadata/00000-") || !strings.HasSuffix(location, ".metadata.json") {
		t.Errorf("metadata_location = %q", location)
	}

	metadata, ok := read(location).(map[string]any)
	if !ok {
		t.Fatalf("metadata is not an object")
	}

	if want := "s3://" + bucket + "/" + name; metadata["location"] != want {
		t.Errorf("location = %v, want %s", metadata["location"], want)
	}

	delete(metadata, "location")
	delete(metadata, "table-uuid")
	delete(metadata, "last-updated-ms")

	columns := []string{}
	for _, column := range table.StorageDescriptor.Columns {
		columns = append(columns, aws.ToString(column.Name)+" "+aws.ToString(column.Type))
	}

	parameters := maps.Clone(table.Parameters)
	delete(parameters, "metadata_location")

	return map[string]any{
		"parameters": parameters,
		"type":       aws.ToString(table.TableType),
		"columns":    columns,
		"metadata":   metadata,
	}
}

// CreateTable with an OpenTableFormatInput writes the first metadata file, which
// is what an Iceberg engine loads the table from.
func TestGlue_IcebergTable(t *testing.T) {
	c := newGlueCatalog(t)
	c.createDatabases(t, "db")
	bucket, read := newGlueBucket(t)

	create := func(input *glue.CreateTableInput, iceberg *types.IcebergInput) error {
		input.CatalogId, input.DatabaseName = c.id, aws.String("db")
		iceberg.MetadataOperation = types.MetadataOperationCreate
		input.OpenTableFormatInput = &types.OpenTableFormatInput{IcebergInput: iceberg}
		_, err := c.client.CreateTable(t.Context(), input)

		return err
	}
	columns := func(name, location string) *glue.CreateTableInput {
		return &glue.CreateTableInput{TableInput: &types.TableInput{
			Name:       aws.String(name),
			TableType:  aws.String("EXTERNAL_TABLE"),
			Parameters: map[string]string{"classification": "parquet"},
			StorageDescriptor: &types.StorageDescriptor{
				Location: aws.String(location),
				Columns: []types.Column{
					{Name: aws.String("id"), Type: aws.String("bigint"), Comment: aws.String("key")},
					{Name: aws.String("price"), Type: aws.String("decimal(10,2)")},
					{Name: aws.String("tags"), Type: aws.String("array<varchar(8)>")},
					{Name: aws.String("at"), Type: aws.String("struct<x:int,m:map<string,double>>")},
				},
			},
			PartitionKeys: []types.Column{{Name: aws.String("day"), Type: aws.String("date")}},
		}}
	}

	if err := create(columns("hive", "s3://"+bucket+"/hive/"), &types.IcebergInput{}); err != nil {
		t.Fatal(err)
	}

	if err := create(columns("first", "s3://"+bucket+"/first/"), &types.IcebergInput{Version: aws.String("1")}); err != nil {
		t.Fatal(err)
	}

	field := func(id int32, name string, kind any) types.IcebergStructField {
		return types.IcebergStructField{Id: id, Name: aws.String(name), Required: id == 1, Type: document.NewLazyDocument(kind)}
	}
	iceberg := &types.CreateIcebergTableInput{
		Location: aws.String("s3://" + bucket + "/native"),
		Schema: &types.IcebergSchema{
			IdentifierFieldIds: []int32{1},
			Fields: []types.IcebergStructField{
				field(1, "id", "long"),
				field(2, "price", "decimal(10, 2)"),
				field(3, "tags", map[string]any{"type": "list", "element-id": 9, "element": "string", "element-required": false}),
				field(4, "at", "timestamptz"),
			},
		},
		PartitionSpec: &types.IcebergPartitionSpec{Fields: []types.IcebergPartitionField{
			{Name: aws.String("at_day"), SourceId: 4, Transform: aws.String("day")},
		}},
		WriteOrder: &types.IcebergSortOrder{OrderId: 1, Fields: []types.IcebergSortField{
			{SourceId: 1, Transform: aws.String("identity"), Direction: types.IcebergSortDirectionDesc, NullOrder: types.IcebergNullOrderNullsLast},
		}},
		Properties: map[string]string{"write.format.default": "parquet"},
	}

	if err := create(&glue.CreateTableInput{Name: aws.String("native")}, &types.IcebergInput{CreateIcebergTableInput: iceberg}); err != nil {
		t.Fatal(err)
	}

	first := icebergTable(t, c, "first", bucket, read)
	got := map[string]any{
		"hive":   icebergTable(t, c, "hive", bucket, read),
		"native": icebergTable(t, c, "native", bucket, read),
	}
	golden.New(t, golden.WithIgnoreOrder(false)).Assert(t.Name(), got)

	// Version 1 of the format names its schema and partition spec once more.
	metadata, _ := first["metadata"].(map[string]any)
	if metadata["format-version"] != 1.0 || metadata["schema"] == nil || metadata["partition-spec"] == nil {
		t.Errorf("metadata of version 1 = %v", metadata)
	}

	// A table whose metadata cannot be written is not created.
	assertAPIErrorCode(t, create(columns("nowhere", "s3://"+uniqueName("missing")+"/t/"), &types.IcebergInput{}), "InvalidInputException")
	assertAPIErrorCode(t, create(columns("nowhere", "file:///tmp/t"), &types.IcebergInput{}), "InvalidInputException")
	assertAPIErrorCode(t, create(columns("hive", "s3://"+bucket+"/again/"), &types.IcebergInput{}), "AlreadyExistsException")

	_, err := c.table(t, "db", "nowhere")
	assertAPIErrorCode(t, err, "EntityNotFoundException")
}
