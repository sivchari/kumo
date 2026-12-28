//go:build integration

package integration

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"io"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/klauspost/compress/zstd"
	"github.com/sivchari/golden"
)

// exportTaskTimeout bounds how long a test waits for an export or import to
// leave IN_PROGRESS.
const exportTaskTimeout = 30 * time.Second

// exportIgnoredFields are the values of an ExportDescription that change from
// one run to the next.
var exportIgnoredFields = []string{
	"ResultMetadata", "ExportArn", "ExportManifest", "ExportTime", "StartTime", "EndTime", "TableId", "TableArn",
	"ClientToken",
}

// importIgnoredFields are the values of an ImportTableDescription that change
// from one run to the next.
var importIgnoredFields = []string{
	"ResultMetadata", "ImportArn", "TableId", "TableArn", "ClientToken", "StartTime", "EndTime", "CloudWatchLogGroupArn",
}

// compressedImportIgnoredFields are the fields to ignore for a finished import
// of compressed objects. Their size depends on the compressor of the Go
// toolchain, so assertProcessedSize checks it against the objects instead.
var compressedImportIgnoredFields = append([]string{"ProcessedSizeBytes"}, importIgnoredFields...)

// assertProcessedSize checks that an import processed every byte stored under
// prefix.
func assertProcessedSize(t *testing.T, client *s3.Client, bucket, prefix string, desc *types.ImportTableDescription) {
	t.Helper()

	listed, err := client.ListObjectsV2(t.Context(), &s3.ListObjectsV2Input{
		Bucket: aws.String(bucket),
		Prefix: aws.String(prefix),
	})
	if err != nil {
		t.Fatalf("failed to list %s/%s: %v", bucket, prefix, err)
	}

	var want int64
	for _, obj := range listed.Contents {
		want += aws.ToInt64(obj.Size)
	}

	if got := aws.ToInt64(desc.ProcessedSizeBytes); want == 0 || got != want {
		t.Fatalf("ProcessedSizeBytes = %d, want the %d bytes under %s/%s", got, want, bucket, prefix)
	}
}

// createExportBucket creates a bucket and removes it, with its objects, when
// the test ends.
func createExportBucket(t *testing.T, client *s3.Client, bucket string) {
	t.Helper()

	if _, err := client.CreateBucket(t.Context(), &s3.CreateBucketInput{Bucket: aws.String(bucket)}); err != nil {
		t.Fatalf("failed to create bucket %s: %v", bucket, err)
	}

	t.Cleanup(func() {
		ctx := context.Background()

		listed, err := client.ListObjectsV2(ctx, &s3.ListObjectsV2Input{Bucket: aws.String(bucket)})
		if err == nil {
			for _, obj := range listed.Contents {
				_, _ = client.DeleteObject(ctx, &s3.DeleteObjectInput{Bucket: aws.String(bucket), Key: obj.Key})
			}
		}

		_, _ = client.DeleteBucket(ctx, &s3.DeleteBucketInput{Bucket: aws.String(bucket)})
	})
}

// listObjectKeys returns the keys under prefix in ascending order.
func listObjectKeys(t *testing.T, client *s3.Client, bucket, prefix string) []string {
	t.Helper()

	listed, err := client.ListObjectsV2(t.Context(), &s3.ListObjectsV2Input{
		Bucket: aws.String(bucket),
		Prefix: aws.String(prefix),
	})
	if err != nil {
		t.Fatalf("failed to list %s/%s: %v", bucket, prefix, err)
	}

	keys := make([]string, 0, len(listed.Contents))
	for _, obj := range listed.Contents {
		keys = append(keys, aws.ToString(obj.Key))
	}

	return keys
}

func getObjectBytes(t *testing.T, client *s3.Client, bucket, key string) []byte {
	t.Helper()

	out, err := client.GetObject(t.Context(), &s3.GetObjectInput{Bucket: aws.String(bucket), Key: aws.String(key)})
	if err != nil {
		t.Fatalf("failed to get %s/%s: %v", bucket, key, err)
	}

	defer func() { _ = out.Body.Close() }()

	body, err := io.ReadAll(out.Body)
	if err != nil {
		t.Fatalf("failed to read %s/%s: %v", bucket, key, err)
	}

	return body
}

func putObjectBytes(t *testing.T, client *s3.Client, bucket, key string, body []byte) {
	t.Helper()

	_, err := client.PutObject(t.Context(), &s3.PutObjectInput{
		Bucket: aws.String(bucket),
		Key:    aws.String(key),
		Body:   bytes.NewReader(body),
	})
	if err != nil {
		t.Fatalf("failed to put %s/%s: %v", bucket, key, err)
	}
}

func gunzipBytes(t *testing.T, data []byte) []byte {
	t.Helper()

	zr, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("failed to open gzip data: %v", err)
	}

	out, err := io.ReadAll(zr)
	if err != nil {
		t.Fatalf("failed to read gzip data: %v", err)
	}

	return out
}

func gzipTestData(t *testing.T, data []byte) []byte {
	t.Helper()

	var buf bytes.Buffer

	zw := gzip.NewWriter(&buf)
	if _, err := zw.Write(data); err != nil {
		t.Fatalf("failed to gzip: %v", err)
	}

	if err := zw.Close(); err != nil {
		t.Fatalf("failed to gzip: %v", err)
	}

	return buf.Bytes()
}

func zstdTestData(t *testing.T, data []byte) []byte {
	t.Helper()

	var buf bytes.Buffer

	zw, err := zstd.NewWriter(&buf)
	if err != nil {
		t.Fatalf("failed to create zstd writer: %v", err)
	}

	if _, err := zw.Write(data); err != nil {
		t.Fatalf("failed to zstd: %v", err)
	}

	if err := zw.Close(); err != nil {
		t.Fatalf("failed to zstd: %v", err)
	}

	return buf.Bytes()
}

// createExportSourceTable creates a table with a string hash key and a number
// range key, fills it with items that use every attribute type and turns point
// in time recovery on.
func createExportSourceTable(t *testing.T, client *dynamodb.Client, tableName string) {
	t.Helper()

	ctx := t.Context()

	_, err := client.CreateTable(ctx, &dynamodb.CreateTableInput{
		TableName: aws.String(tableName),
		KeySchema: []types.KeySchemaElement{
			{AttributeName: aws.String("pk"), KeyType: types.KeyTypeHash},
			{AttributeName: aws.String("sk"), KeyType: types.KeyTypeRange},
		},
		AttributeDefinitions: []types.AttributeDefinition{
			{AttributeName: aws.String("pk"), AttributeType: types.ScalarAttributeTypeS},
			{AttributeName: aws.String("sk"), AttributeType: types.ScalarAttributeTypeN},
		},
		BillingMode: types.BillingModePayPerRequest,
	})
	if err != nil {
		t.Fatalf("failed to create table: %v", err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteTable(context.Background(), &dynamodb.DeleteTableInput{TableName: aws.String(tableName)})
	})

	items := []map[string]types.AttributeValue{
		{
			"pk":      &types.AttributeValueMemberS{Value: "item-1"},
			"sk":      &types.AttributeValueMemberN{Value: "1"},
			"text":    &types.AttributeValueMemberS{Value: "line\nbreak \"quoted\" \\ 日本語"},
			"number":  &types.AttributeValueMemberN{Value: "-12.5"},
			"big":     &types.AttributeValueMemberN{Value: "10000000000"},
			"binary":  &types.AttributeValueMemberB{Value: []byte{0, 1, 2, 255}},
			"flag":    &types.AttributeValueMemberBOOL{Value: true},
			"nothing": &types.AttributeValueMemberNULL{Value: true},
			"strs":    &types.AttributeValueMemberSS{Value: []string{"a", "b"}},
			"nums":    &types.AttributeValueMemberNS{Value: []string{"1", "2.5"}},
			"bins":    &types.AttributeValueMemberBS{Value: [][]byte{{1}, {2, 3}}},
			"list": &types.AttributeValueMemberL{Value: []types.AttributeValue{
				&types.AttributeValueMemberS{Value: "x"},
				&types.AttributeValueMemberN{Value: "7"},
				&types.AttributeValueMemberL{Value: []types.AttributeValue{}},
			}},
			"map": &types.AttributeValueMemberM{Value: map[string]types.AttributeValue{
				"inner":      &types.AttributeValueMemberS{Value: "v"},
				"with space": &types.AttributeValueMemberBOOL{Value: false},
			}},
		},
		{
			"pk":   &types.AttributeValueMemberS{Value: "item-1"},
			"sk":   &types.AttributeValueMemberN{Value: "2"},
			"text": &types.AttributeValueMemberS{Value: "second"},
		},
		{
			"pk": &types.AttributeValueMemberS{Value: "item-2"},
			"sk": &types.AttributeValueMemberN{Value: "1"},
		},
	}

	for _, item := range items {
		if _, err := client.PutItem(ctx, &dynamodb.PutItemInput{TableName: aws.String(tableName), Item: item}); err != nil {
			t.Fatalf("failed to put item: %v", err)
		}
	}

	enablePointInTimeRecovery(t, client, tableName)
}

func enablePointInTimeRecovery(t *testing.T, client *dynamodb.Client, tableName string) {
	t.Helper()

	_, err := client.UpdateContinuousBackups(t.Context(), &dynamodb.UpdateContinuousBackupsInput{
		TableName: aws.String(tableName),
		PointInTimeRecoverySpecification: &types.PointInTimeRecoverySpecification{
			PointInTimeRecoveryEnabled: aws.Bool(true),
		},
	})
	if err != nil {
		t.Fatalf("failed to enable point in time recovery: %v", err)
	}
}

// tableARN looks up the ARN of a table.
func tableARN(t *testing.T, client *dynamodb.Client, tableName string) string {
	t.Helper()

	out, err := client.DescribeTable(t.Context(), &dynamodb.DescribeTableInput{TableName: aws.String(tableName)})
	if err != nil {
		t.Fatalf("failed to describe table: %v", err)
	}

	return aws.ToString(out.Table.TableArn)
}

// waitForExport waits until the export leaves IN_PROGRESS and returns its
// final description.
func waitForExport(t *testing.T, client *dynamodb.Client, exportArn string) *types.ExportDescription {
	t.Helper()

	var desc *types.ExportDescription

	waitFor(t, exportTaskTimeout, "export to finish", func() bool {
		out, err := client.DescribeExport(t.Context(), &dynamodb.DescribeExportInput{ExportArn: aws.String(exportArn)})
		if err != nil {
			t.Fatalf("failed to describe export: %v", err)
		}

		desc = out.ExportDescription

		return desc.ExportStatus != types.ExportStatusInProgress
	})

	return desc
}

// waitForImport waits until the import leaves IN_PROGRESS and returns its
// final description.
func waitForImport(t *testing.T, client *dynamodb.Client, importArn string) *types.ImportTableDescription {
	t.Helper()

	var desc *types.ImportTableDescription

	waitFor(t, exportTaskTimeout, "import to finish", func() bool {
		out, err := client.DescribeImport(t.Context(), &dynamodb.DescribeImportInput{ImportArn: aws.String(importArn)})
		if err != nil {
			t.Fatalf("failed to describe import: %v", err)
		}

		desc = out.ImportTableDescription

		return desc.ImportStatus != types.ImportStatusInProgress
	})

	return desc
}

// scanSorted returns every item of a table ordered by its keys.
func scanSorted(t *testing.T, client *dynamodb.Client, tableName string) []map[string]types.AttributeValue {
	t.Helper()

	out, err := client.Scan(t.Context(), &dynamodb.ScanInput{TableName: aws.String(tableName)})
	if err != nil {
		t.Fatalf("failed to scan %s: %v", tableName, err)
	}

	items := out.Items

	sort.Slice(items, func(i, j int) bool {
		return keyOf(t, items[i]) < keyOf(t, items[j])
	})

	return items
}

func keyOf(t *testing.T, item map[string]types.AttributeValue) string {
	t.Helper()

	data, err := json.Marshal(map[string]types.AttributeValue{"pk": item["pk"], "sk": item["sk"]})
	if err != nil {
		t.Fatalf("failed to marshal key: %v", err)
	}

	return string(data)
}

// exportDataKeys returns the keys of the data files under an export's folder.
func exportDataKeys(t *testing.T, client *s3.Client, bucket, folder string) []string {
	t.Helper()

	return listObjectKeys(t, client, bucket, folder+"/data/")
}

// TestDynamoDB_ExportTableToPointInTime_DynamoDBJSON exports a table in
// DYNAMODB_JSON and checks the S3 layout and the files AWS documents.
func TestDynamoDB_ExportTableToPointInTime_DynamoDBJSON(t *testing.T) {
	ddb := newDynamoDBClient(t)
	s3c := newS3Client(t)
	ctx := t.Context()
	tableName := "test-export-json-table"
	bucket := "test-export-json-bucket"

	createExportBucket(t, s3c, bucket)
	createExportSourceTable(t, ddb, tableName)

	backups, err := ddb.DescribeContinuousBackups(ctx, &dynamodb.DescribeContinuousBackupsInput{TableName: aws.String(tableName)})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata", "EarliestRestorableDateTime", "LatestRestorableDateTime")).
		Assert(t.Name()+"_continuous_backups", backups)

	started, err := ddb.ExportTableToPointInTime(ctx, &dynamodb.ExportTableToPointInTimeInput{
		TableArn: aws.String(tableARN(t, ddb, tableName)),
		S3Bucket: aws.String(bucket),
		S3Prefix: aws.String("exports/json"),
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields(exportIgnoredFields...)).Assert(t.Name()+"_started", started)

	done := waitForExport(t, ddb, aws.ToString(started.ExportDescription.ExportArn))

	golden.New(t, golden.WithIgnoreFields(exportIgnoredFields...)).Assert(t.Name()+"_completed", done)

	exportID := aws.ToString(done.ExportArn)[strings.LastIndex(aws.ToString(done.ExportArn), "/")+1:]
	folder := "exports/json/AWSDynamoDB/" + exportID

	if got, want := aws.ToString(done.ExportManifest), folder+"/manifest-summary.json"; got != want {
		t.Fatalf("ExportManifest = %q, want %q", got, want)
	}

	if !strings.HasPrefix(aws.ToString(done.ExportArn), aws.ToString(started.ExportDescription.TableArn)+"/export/") {
		t.Fatalf("ExportArn = %q, want <table ARN>/export/<id>", aws.ToString(done.ExportArn))
	}

	keys := listObjectKeys(t, s3c, bucket, "exports/json/")

	var layout []string

	for _, key := range keys {
		if strings.HasPrefix(key, folder+"/data/") && strings.HasSuffix(key, ".json.gz") {
			key = folder + "/data/<file>.json.gz"
		}

		layout = append(layout, strings.Replace(key, exportID, "<exportId>", 1))
	}

	golden.New(t).Assert(t.Name()+"_layout", layout)

	var summary map[string]any
	if err := json.Unmarshal(getObjectBytes(t, s3c, bucket, folder+"/manifest-summary.json"), &summary); err != nil {
		t.Fatalf("manifest-summary.json is not JSON: %v", err)
	}

	golden.New(t, golden.WithIgnoreFields("exportArn", "startTime", "endTime", "exportTime", "tableArn", "tableId", "manifestFilesS3Key")).
		Assert(t.Name()+"_manifest_summary", summary)

	if got, want := summary["manifestFilesS3Key"], folder+"/manifest-files.json"; got != want {
		t.Fatalf("manifestFilesS3Key = %v, want %v", got, want)
	}

	files := strings.Split(strings.TrimSpace(string(getObjectBytes(t, s3c, bucket, folder+"/manifest-files.json"))), "\n")
	if len(files) != 1 {
		t.Fatalf("manifest-files.json has %d lines, want 1", len(files))
	}

	var entry map[string]any
	if err := json.Unmarshal([]byte(files[0]), &entry); err != nil {
		t.Fatalf("manifest-files.json line is not JSON: %v", err)
	}

	dataKeys := exportDataKeys(t, s3c, bucket, folder)
	if len(dataKeys) != 1 || entry["dataFileS3Key"] != dataKeys[0] {
		t.Fatalf("manifest-files.json = %v, want the data file %v", entry, dataKeys)
	}

	golden.New(t, golden.WithIgnoreFields("md5Checksum", "etag", "dataFileS3Key")).Assert(t.Name()+"_manifest_files", entry)

	lines := strings.Split(strings.TrimSpace(string(gunzipBytes(t, getObjectBytes(t, s3c, bucket, dataKeys[0])))), "\n")

	golden.New(t).Assert(t.Name()+"_data", lines)
}

// TestDynamoDB_ExportTableToPointInTime_Ion exports a table in the Ion text
// format.
func TestDynamoDB_ExportTableToPointInTime_Ion(t *testing.T) {
	ddb := newDynamoDBClient(t)
	s3c := newS3Client(t)
	ctx := t.Context()
	tableName := "test-export-ion-table"
	bucket := "test-export-ion-bucket"

	createExportBucket(t, s3c, bucket)
	createExportSourceTable(t, ddb, tableName)

	started, err := ddb.ExportTableToPointInTime(ctx, &dynamodb.ExportTableToPointInTimeInput{
		TableArn:     aws.String(tableARN(t, ddb, tableName)),
		S3Bucket:     aws.String(bucket),
		ExportFormat: types.ExportFormatIon,
	})
	if err != nil {
		t.Fatal(err)
	}

	done := waitForExport(t, ddb, aws.ToString(started.ExportDescription.ExportArn))

	golden.New(t, golden.WithIgnoreFields(exportIgnoredFields...)).Assert(t.Name()+"_completed", done)

	exportID := aws.ToString(done.ExportArn)[strings.LastIndex(aws.ToString(done.ExportArn), "/")+1:]
	folder := "AWSDynamoDB/" + exportID

	dataKeys := exportDataKeys(t, s3c, bucket, folder)
	if len(dataKeys) != 1 || !strings.HasSuffix(dataKeys[0], ".ion.gz") {
		t.Fatalf("data files = %v, want one .ion.gz file", dataKeys)
	}

	lines := strings.Split(strings.TrimSpace(string(gunzipBytes(t, getObjectBytes(t, s3c, bucket, dataKeys[0])))), "\n")

	golden.New(t).Assert(t.Name()+"_data", lines)

	var summary map[string]any
	if err := json.Unmarshal(getObjectBytes(t, s3c, bucket, folder+"/manifest-summary.json"), &summary); err != nil {
		t.Fatalf("manifest-summary.json is not JSON: %v", err)
	}

	if summary["outputFormat"] != "ION" || summary["s3Prefix"] != nil {
		t.Fatalf("manifest summary = %v, want outputFormat ION and a null s3Prefix", summary)
	}
}

// TestDynamoDB_ExportImportRoundTrip exports a table to S3 and imports the
// data files into a new table, for every format and compression the pair
// supports.
func TestDynamoDB_ExportImportRoundTrip(t *testing.T) {
	tests := []struct {
		name        string
		export      types.ExportFormat
		input       types.InputFormat
		compression types.InputCompressionType
		recompress  func(*testing.T, []byte) []byte
	}{
		{name: "dynamodb_json_gzip", export: types.ExportFormatDynamodbJson, input: types.InputFormatDynamodbJson, compression: types.InputCompressionTypeGzip},
		{name: "ion_gzip", export: types.ExportFormatIon, input: types.InputFormatIon, compression: types.InputCompressionTypeGzip},
		{
			name: "dynamodb_json_none", export: types.ExportFormatDynamodbJson, input: types.InputFormatDynamodbJson,
			compression: types.InputCompressionTypeNone, recompress: gunzipBytes,
		},
		{
			name: "ion_zstd", export: types.ExportFormatIon, input: types.InputFormatIon,
			compression: types.InputCompressionTypeZstd, recompress: func(t *testing.T, data []byte) []byte { return zstdTestData(t, gunzipBytes(t, data)) },
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ddb := newDynamoDBClient(t)
			s3c := newS3Client(t)
			ctx := t.Context()
			sourceName := "test-roundtrip-" + strings.ReplaceAll(tt.name, "_", "-") + "-src"
			targetName := "test-roundtrip-" + strings.ReplaceAll(tt.name, "_", "-") + "-dst"
			bucket := "test-roundtrip-" + strings.ReplaceAll(tt.name, "_", "-")

			createExportBucket(t, s3c, bucket)
			createExportSourceTable(t, ddb, sourceName)

			started, err := ddb.ExportTableToPointInTime(ctx, &dynamodb.ExportTableToPointInTimeInput{
				TableArn:     aws.String(tableARN(t, ddb, sourceName)),
				S3Bucket:     aws.String(bucket),
				S3Prefix:     aws.String("out"),
				ExportFormat: tt.export,
			})
			if err != nil {
				t.Fatal(err)
			}

			done := waitForExport(t, ddb, aws.ToString(started.ExportDescription.ExportArn))
			if done.ExportStatus != types.ExportStatusCompleted {
				t.Fatalf("export status = %s (%s), want COMPLETED", done.ExportStatus, aws.ToString(done.FailureMessage))
			}

			exportID := aws.ToString(done.ExportArn)[strings.LastIndex(aws.ToString(done.ExportArn), "/")+1:]
			dataPrefix := "out/AWSDynamoDB/" + exportID + "/data/"

			if tt.recompress != nil {
				for _, key := range listObjectKeys(t, s3c, bucket, dataPrefix) {
					putObjectBytes(t, s3c, bucket, "reencoded/"+key[strings.LastIndex(key, "/")+1:], tt.recompress(t, getObjectBytes(t, s3c, bucket, key)))
				}

				dataPrefix = "reencoded/"
			}

			imported, err := ddb.ImportTable(ctx, &dynamodb.ImportTableInput{
				InputFormat:          tt.input,
				InputCompressionType: tt.compression,
				S3BucketSource:       &types.S3BucketSource{S3Bucket: aws.String(bucket), S3KeyPrefix: aws.String(dataPrefix)},
				TableCreationParameters: &types.TableCreationParameters{
					TableName: aws.String(targetName),
					KeySchema: []types.KeySchemaElement{
						{AttributeName: aws.String("pk"), KeyType: types.KeyTypeHash},
						{AttributeName: aws.String("sk"), KeyType: types.KeyTypeRange},
					},
					AttributeDefinitions: []types.AttributeDefinition{
						{AttributeName: aws.String("pk"), AttributeType: types.ScalarAttributeTypeS},
						{AttributeName: aws.String("sk"), AttributeType: types.ScalarAttributeTypeN},
					},
					BillingMode: types.BillingModePayPerRequest,
				},
			})
			if err != nil {
				t.Fatal(err)
			}

			t.Cleanup(func() {
				_, _ = ddb.DeleteTable(context.Background(), &dynamodb.DeleteTableInput{TableName: aws.String(targetName)})
			})

			// The key prefix holds the export ID, which changes from run to run.
			roundTripIgnored := append([]string{"S3KeyPrefix"}, importIgnoredFields...)

			golden.New(t, golden.WithIgnoreFields(roundTripIgnored...)).Assert(t.Name()+"_started", imported)

			finished := waitForImport(t, ddb, aws.ToString(imported.ImportTableDescription.ImportArn))

			assertProcessedSize(t, s3c, bucket, dataPrefix, finished)

			golden.New(t, golden.WithIgnoreFields(append([]string{"S3KeyPrefix"}, compressedImportIgnoredFields...)...)).
				Assert(t.Name()+"_completed", finished)

			table, err := ddb.DescribeTable(ctx, &dynamodb.DescribeTableInput{TableName: aws.String(targetName)})
			if err != nil {
				t.Fatal(err)
			}

			if table.Table.TableStatus != types.TableStatusActive || aws.ToInt64(table.Table.ItemCount) != 3 {
				t.Fatalf("imported table = %s with %d items, want ACTIVE with 3", table.Table.TableStatus, aws.ToInt64(table.Table.ItemCount))
			}

			want, err := json.Marshal(scanSorted(t, ddb, sourceName))
			if err != nil {
				t.Fatal(err)
			}

			got, err := json.Marshal(scanSorted(t, ddb, targetName))
			if err != nil {
				t.Fatal(err)
			}

			if string(got) != string(want) {
				t.Fatalf("imported items differ from the exported ones\n got: %s\nwant: %s", got, want)
			}
		})
	}
}

// TestDynamoDB_ExportTableToPointInTime_Errors covers the requests an export
// refuses.
func TestDynamoDB_ExportTableToPointInTime_Errors(t *testing.T) {
	ddb := newDynamoDBClient(t)
	s3c := newS3Client(t)
	ctx := t.Context()
	bucket := "test-export-errors-bucket"
	pitrTable := "test-export-errors-pitr"
	plainTable := "test-export-errors-plain"

	createExportBucket(t, s3c, bucket)
	createExportSourceTable(t, ddb, pitrTable)
	createSimpleStringKeyTable(t, ddb, plainTable)

	pitrARN := tableARN(t, ddb, pitrTable)
	plainARN := tableARN(t, ddb, plainTable)
	missingARN := strings.Replace(pitrARN, pitrTable, "test-export-errors-missing", 1)

	tests := []struct {
		name  string
		input *dynamodb.ExportTableToPointInTimeInput
	}{
		{"pitr_disabled", &dynamodb.ExportTableToPointInTimeInput{TableArn: aws.String(plainARN), S3Bucket: aws.String(bucket)}},
		{"table_not_found", &dynamodb.ExportTableToPointInTimeInput{TableArn: aws.String(missingARN), S3Bucket: aws.String(bucket)}},
		{"malformed_table_arn", &dynamodb.ExportTableToPointInTimeInput{TableArn: aws.String("not-an-arn"), S3Bucket: aws.String(bucket)}},
		{"invalid_bucket_name", &dynamodb.ExportTableToPointInTimeInput{TableArn: aws.String(pitrARN), S3Bucket: aws.String("bad bucket!")}},
		{"invalid_format", &dynamodb.ExportTableToPointInTimeInput{TableArn: aws.String(pitrARN), S3Bucket: aws.String(bucket), ExportFormat: "CSV"}},
		{"export_time_in_future", &dynamodb.ExportTableToPointInTimeInput{
			TableArn: aws.String(pitrARN), S3Bucket: aws.String(bucket), ExportTime: aws.Time(time.Now().Add(time.Hour)),
		}},
		{"export_time_before_pitr", &dynamodb.ExportTableToPointInTimeInput{
			TableArn: aws.String(pitrARN), S3Bucket: aws.String(bucket), ExportTime: aws.Time(time.Now().Add(-time.Hour)),
		}},
		{"incremental_without_specification", &dynamodb.ExportTableToPointInTimeInput{
			TableArn: aws.String(pitrARN), S3Bucket: aws.String(bucket), ExportType: types.ExportTypeIncrementalExport,
		}},
		{"incremental_unsupported", &dynamodb.ExportTableToPointInTimeInput{
			TableArn: aws.String(pitrARN), S3Bucket: aws.String(bucket), ExportType: types.ExportTypeIncrementalExport,
			IncrementalExportSpecification: &types.IncrementalExportSpecification{
				ExportFromTime: aws.Time(time.Now().Add(-time.Hour)),
				ExportToTime:   aws.Time(time.Now()),
				ExportViewType: types.ExportViewTypeNewAndOldImages,
			},
		}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := ddb.ExportTableToPointInTime(ctx, tt.input)

			golden.New(t).Assert(t.Name(), dynamoDBErrorSummary(t, err))
		})
	}

	_, err := ddb.DescribeExport(ctx, &dynamodb.DescribeExportInput{
		ExportArn: aws.String(pitrARN + "/export/01234567890123-abcdef01"),
	})

	golden.New(t).Assert(t.Name()+"_unknown_export", dynamoDBErrorSummary(t, err))
}

// TestDynamoDB_ExportTableToPointInTime_MissingBucket fails the export, not
// the request, when the bucket does not exist.
func TestDynamoDB_ExportTableToPointInTime_MissingBucket(t *testing.T) {
	ddb := newDynamoDBClient(t)
	ctx := t.Context()
	tableName := "test-export-nobucket-table"

	createExportSourceTable(t, ddb, tableName)

	started, err := ddb.ExportTableToPointInTime(ctx, &dynamodb.ExportTableToPointInTimeInput{
		TableArn: aws.String(tableARN(t, ddb, tableName)),
		S3Bucket: aws.String("test-export-bucket-that-does-not-exist"),
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields(exportIgnoredFields...)).Assert(t.Name()+"_started", started)

	done := waitForExport(t, ddb, aws.ToString(started.ExportDescription.ExportArn))

	golden.New(t, golden.WithIgnoreFields(exportIgnoredFields...)).Assert(t.Name()+"_failed", done)
}

// TestDynamoDB_ExportTableToPointInTime_ClientToken makes a repeated request
// with the same ClientToken return the same export and a changed one conflict.
func TestDynamoDB_ExportTableToPointInTime_ClientToken(t *testing.T) {
	ddb := newDynamoDBClient(t)
	s3c := newS3Client(t)
	ctx := t.Context()
	tableName := "test-export-token-table"
	bucket := "test-export-token-bucket"

	createExportBucket(t, s3c, bucket)
	createExportSourceTable(t, ddb, tableName)

	input := &dynamodb.ExportTableToPointInTimeInput{
		TableArn:    aws.String(tableARN(t, ddb, tableName)),
		S3Bucket:    aws.String(bucket),
		ClientToken: aws.String("test-export-token"),
	}

	first, err := ddb.ExportTableToPointInTime(ctx, input)
	if err != nil {
		t.Fatal(err)
	}

	second, err := ddb.ExportTableToPointInTime(ctx, input)
	if err != nil {
		t.Fatal(err)
	}

	if aws.ToString(first.ExportDescription.ExportArn) != aws.ToString(second.ExportDescription.ExportArn) {
		t.Fatalf("repeated request made export %s, want %s", aws.ToString(second.ExportDescription.ExportArn), aws.ToString(first.ExportDescription.ExportArn))
	}

	changed := *input
	changed.S3Prefix = aws.String("another")

	_, err = ddb.ExportTableToPointInTime(ctx, &changed)

	golden.New(t).Assert(t.Name()+"_conflict", dynamoDBErrorSummary(t, err))

	waitForExport(t, ddb, aws.ToString(first.ExportDescription.ExportArn))
}

// TestDynamoDB_ListExports pages through the exports of a table, newest ARN
// first.
func TestDynamoDB_ListExports(t *testing.T) {
	ddb := newDynamoDBClient(t)
	s3c := newS3Client(t)
	ctx := t.Context()
	// Exports outlive their table, so a name unique to the run keeps the
	// exports of earlier runs out of the listing.
	tableName := uniqueName("test-list-exports")
	bucket := "test-list-exports-bucket"

	createExportBucket(t, s3c, bucket)
	createExportSourceTable(t, ddb, tableName)

	arn := tableARN(t, ddb, tableName)

	var want []string

	for range 3 {
		out, err := ddb.ExportTableToPointInTime(ctx, &dynamodb.ExportTableToPointInTimeInput{TableArn: aws.String(arn), S3Bucket: aws.String(bucket)})
		if err != nil {
			t.Fatal(err)
		}

		want = append(want, aws.ToString(out.ExportDescription.ExportArn))
	}

	sort.Sort(sort.Reverse(sort.StringSlice(want)))

	for _, exportArn := range want {
		waitForExport(t, ddb, exportArn)
	}

	var (
		got       []string
		nextToken *string
		pages     int
	)

	for {
		out, err := ddb.ListExports(ctx, &dynamodb.ListExportsInput{TableArn: aws.String(arn), MaxResults: aws.Int32(2), NextToken: nextToken})
		if err != nil {
			t.Fatal(err)
		}

		pages++

		for _, summary := range out.ExportSummaries {
			if summary.ExportStatus != types.ExportStatusCompleted || summary.ExportType != types.ExportTypeFullExport {
				t.Fatalf("summary = %s %s, want COMPLETED FULL_EXPORT", summary.ExportStatus, summary.ExportType)
			}

			got = append(got, aws.ToString(summary.ExportArn))
		}

		if nextToken = out.NextToken; nextToken == nil {
			break
		}
	}

	if pages != 2 || strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("ListExports returned %v in %d pages, want %v in 2 pages", got, pages, want)
	}

	_, err := ddb.ListExports(ctx, &dynamodb.ListExportsInput{MaxResults: aws.Int32(26)})

	golden.New(t).Assert(t.Name()+"_invalid_max_results", dynamoDBErrorSummary(t, err))
}

// importTableInput builds an ImportTable request into a table with a string
// hash key.
func importTableInput(bucket, prefix, tableName string, format types.InputFormat, compression types.InputCompressionType) *dynamodb.ImportTableInput {
	return &dynamodb.ImportTableInput{
		InputFormat:          format,
		InputCompressionType: compression,
		S3BucketSource:       &types.S3BucketSource{S3Bucket: aws.String(bucket), S3KeyPrefix: aws.String(prefix)},
		TableCreationParameters: &types.TableCreationParameters{
			TableName:            aws.String(tableName),
			KeySchema:            []types.KeySchemaElement{{AttributeName: aws.String("pk"), KeyType: types.KeyTypeHash}},
			AttributeDefinitions: []types.AttributeDefinition{{AttributeName: aws.String("pk"), AttributeType: types.ScalarAttributeTypeS}},
			BillingMode:          types.BillingModePayPerRequest,
		},
	}
}

// TestDynamoDB_ImportTable_CSV imports CSV with the header in the file and with
// the headers and delimiter in the request.
func TestDynamoDB_ImportTable_CSV(t *testing.T) {
	ddb := newDynamoDBClient(t)
	s3c := newS3Client(t)
	ctx := t.Context()
	bucket := "test-import-csv-bucket"

	createExportBucket(t, s3c, bucket)

	putObjectBytes(t, s3c, bucket, "plain/data.csv", []byte("pk,name,age\nu1,Alice,30\nu2,\"Bob, Jr.\",\nu3,Carol,41\n"))
	putObjectBytes(t, s3c, bucket, "headers/data.csv.gz", gzipTestData(t, []byte("u1;Alice;30\nu2;Bob;\n")))

	t.Run("header_in_file", func(t *testing.T) {
		tableName := "test-import-csv-plain"

		input := importTableInput(bucket, "plain/", tableName, types.InputFormatCsv, types.InputCompressionTypeNone)
		input.TableCreationParameters.AttributeDefinitions = append(input.TableCreationParameters.AttributeDefinitions,
			types.AttributeDefinition{AttributeName: aws.String("name"), AttributeType: types.ScalarAttributeTypeS})
		input.TableCreationParameters.GlobalSecondaryIndexes = []types.GlobalSecondaryIndex{{
			IndexName:  aws.String("by-name"),
			KeySchema:  []types.KeySchemaElement{{AttributeName: aws.String("name"), KeyType: types.KeyTypeHash}},
			Projection: &types.Projection{ProjectionType: types.ProjectionTypeKeysOnly},
		}}

		started, err := ddb.ImportTable(ctx, input)
		if err != nil {
			t.Fatal(err)
		}

		t.Cleanup(func() {
			_, _ = ddb.DeleteTable(context.Background(), &dynamodb.DeleteTableInput{TableName: aws.String(tableName)})
		})

		done := waitForImport(t, ddb, aws.ToString(started.ImportTableDescription.ImportArn))

		golden.New(t, golden.WithIgnoreFields(importIgnoredFields...)).Assert(t.Name()+"_completed", done)
		golden.New(t).Assert(t.Name()+"_items", scanSorted(t, ddb, tableName))

		indexed, err := ddb.Query(ctx, &dynamodb.QueryInput{
			TableName: aws.String(tableName), IndexName: aws.String("by-name"),
			KeyConditionExpression:    aws.String("#n = :n"),
			ExpressionAttributeNames:  map[string]string{"#n": "name"},
			ExpressionAttributeValues: dynamoDBItem{":n": dynamoDBString("Alice")},
		})
		if err != nil {
			t.Fatal(err)
		}

		golden.New(t).Assert(t.Name()+"_index", indexed.Items)
	})

	t.Run("headers_and_delimiter_in_request", func(t *testing.T) {
		tableName := "test-import-csv-headers"

		input := importTableInput(bucket, "headers/", tableName, types.InputFormatCsv, types.InputCompressionTypeGzip)
		input.InputFormatOptions = &types.InputFormatOptions{Csv: &types.CsvOptions{
			Delimiter:  aws.String(";"),
			HeaderList: []string{"pk", "name", "age"},
		}}

		started, err := ddb.ImportTable(ctx, input)
		if err != nil {
			t.Fatal(err)
		}

		t.Cleanup(func() {
			_, _ = ddb.DeleteTable(context.Background(), &dynamodb.DeleteTableInput{TableName: aws.String(tableName)})
		})

		done := waitForImport(t, ddb, aws.ToString(started.ImportTableDescription.ImportArn))

		assertProcessedSize(t, s3c, bucket, "headers/", done)
		golden.New(t, golden.WithIgnoreFields(compressedImportIgnoredFields...)).Assert(t.Name()+"_completed", done)
		golden.New(t).Assert(t.Name()+"_items", scanSorted(t, ddb, tableName))
	})
}

// TestDynamoDB_ImportTable_ItemValidationErrors fails the import when records
// are bad but keeps the table with the records that passed.
func TestDynamoDB_ImportTable_ItemValidationErrors(t *testing.T) {
	ddb := newDynamoDBClient(t)
	s3c := newS3Client(t)
	ctx := t.Context()
	bucket := "test-import-invalid-bucket"
	tableName := "test-import-invalid-table"

	createExportBucket(t, s3c, bucket)

	lines := strings.Join([]string{
		`{"Item":{"pk":{"S":"good-1"},"v":{"N":"1"}}}`,
		`{"Item":{"v":{"S":"missing key"}}}`,
		`{"Item":{"pk":{"N":"1"}}}`,
		`{"Item":{"pk":{"S":""}}}`,
		`{"Item":{"pk":{"S":"null-element"},"v":{"L":[null]}}}`,
		`not json`,
		`{"Item":{"pk":{"S":"good-2"}}}`,
		`{"Item":{"pk":{"S":"good-1"},"v":{"N":"2"}}}`,
		``,
	}, "\n")

	putObjectBytes(t, s3c, bucket, "data/part-1.json", []byte(lines))

	started, err := ddb.ImportTable(ctx, importTableInput(bucket, "data/", tableName, types.InputFormatDynamodbJson, ""))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = ddb.DeleteTable(context.Background(), &dynamodb.DeleteTableInput{TableName: aws.String(tableName)})
	})

	done := waitForImport(t, ddb, aws.ToString(started.ImportTableDescription.ImportArn))

	golden.New(t, golden.WithIgnoreFields(importIgnoredFields...)).Assert(t.Name()+"_failed", done)
	golden.New(t).Assert(t.Name()+"_items", scanSorted(t, ddb, tableName))
}

// TestDynamoDB_ImportTable_MissingBucket fails the import, not the request,
// and leaves no table behind.
func TestDynamoDB_ImportTable_MissingBucket(t *testing.T) {
	ddb := newDynamoDBClient(t)
	ctx := t.Context()
	tableName := "test-import-nobucket-table"

	started, err := ddb.ImportTable(ctx, importTableInput("test-import-bucket-that-does-not-exist", "", tableName, types.InputFormatDynamodbJson, ""))
	if err != nil {
		t.Fatal(err)
	}

	done := waitForImport(t, ddb, aws.ToString(started.ImportTableDescription.ImportArn))

	golden.New(t, golden.WithIgnoreFields(importIgnoredFields...)).Assert(t.Name()+"_failed", done)

	_, err = ddb.DescribeTable(ctx, &dynamodb.DescribeTableInput{TableName: aws.String(tableName)})

	golden.New(t).Assert(t.Name()+"_table", dynamoDBErrorSummary(t, err))

	// A prefix that holds no objects fails the import the same way.
	bucket := "test-import-empty-prefix-bucket"
	createExportBucket(t, newS3Client(t), bucket)

	empty, err := ddb.ImportTable(ctx, importTableInput(bucket, "nothing/", tableName, types.InputFormatDynamodbJson, ""))
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields(importIgnoredFields...)).
		Assert(t.Name()+"_empty_prefix", waitForImport(t, ddb, aws.ToString(empty.ImportTableDescription.ImportArn)))
}

// TestDynamoDB_ImportTable_Errors covers the requests an import refuses.
func TestDynamoDB_ImportTable_Errors(t *testing.T) {
	ddb := newDynamoDBClient(t)
	s3c := newS3Client(t)
	ctx := t.Context()
	bucket := "test-import-errors-bucket"
	existing := "test-import-errors-existing"

	createExportBucket(t, s3c, bucket)
	createSimpleStringKeyTable(t, ddb, existing)

	putObjectBytes(t, s3c, bucket, "data.json", []byte(`{"Item":{"pk":{"S":"a"}}}`+"\n"))

	token := importTableInput(bucket, "", "test-import-errors-token", types.InputFormatDynamodbJson, "")
	token.ClientToken = aws.String("test-import-token")

	started, err := ddb.ImportTable(ctx, token)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = ddb.DeleteTable(context.Background(), &dynamodb.DeleteTableInput{TableName: aws.String("test-import-errors-token")})
	})

	repeated, err := ddb.ImportTable(ctx, token)
	if err != nil {
		t.Fatalf("repeating a request with the same ClientToken failed: %v", err)
	}

	if aws.ToString(repeated.ImportTableDescription.ImportArn) != aws.ToString(started.ImportTableDescription.ImportArn) {
		t.Fatalf("repeated request made import %s, want %s",
			aws.ToString(repeated.ImportTableDescription.ImportArn), aws.ToString(started.ImportTableDescription.ImportArn))
	}

	waitForImport(t, ddb, aws.ToString(started.ImportTableDescription.ImportArn))

	changed := importTableInput(bucket, "other/", "test-import-errors-token", types.InputFormatDynamodbJson, "")
	changed.ClientToken = aws.String("test-import-token")

	badSource := importTableInput(bucket, "", "test-import-errors-new", types.InputFormatDynamodbJson, "")
	badSource.S3BucketSource.S3Bucket = aws.String("bad bucket!")

	undefinedKey := importTableInput(bucket, "", "test-import-errors-new", types.InputFormatDynamodbJson, "")
	undefinedKey.TableCreationParameters.KeySchema = []types.KeySchemaElement{{AttributeName: aws.String("other"), KeyType: types.KeyTypeHash}}

	tests := []struct {
		name  string
		input *dynamodb.ImportTableInput
	}{
		{"table_exists", importTableInput(bucket, "", existing, types.InputFormatDynamodbJson, "")},
		{"client_token_conflict", changed},
		{"invalid_format", importTableInput(bucket, "", "test-import-errors-new", "XML", "")},
		{"invalid_compression", importTableInput(bucket, "", "test-import-errors-new", types.InputFormatCsv, "BZIP2")},
		{"invalid_bucket_name", badSource},
		{"invalid_table_name", importTableInput(bucket, "", "x", types.InputFormatCsv, "")},
		{"undefined_key_attribute", undefinedKey},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := ddb.ImportTable(ctx, tt.input)

			golden.New(t).Assert(t.Name(), dynamoDBErrorSummary(t, err))
		})
	}

	_, err = ddb.DescribeImport(ctx, &dynamodb.DescribeImportInput{
		ImportArn: aws.String(aws.ToString(started.ImportTableDescription.TableArn) + "/import/01234567890123-abcdef01"),
	})

	golden.New(t).Assert(t.Name()+"_unknown_import", dynamoDBErrorSummary(t, err))
}

// TestDynamoDB_ListImports pages through the imports into a table.
func TestDynamoDB_ListImports(t *testing.T) {
	ddb := newDynamoDBClient(t)
	s3c := newS3Client(t)
	ctx := t.Context()
	bucket := "test-list-imports-bucket"

	createExportBucket(t, s3c, bucket)
	putObjectBytes(t, s3c, bucket, "data.json", []byte(`{"Item":{"pk":{"S":"a"}}}`+"\n"))

	// Imports outlive their table, so names unique to the run keep the imports
	// of earlier runs out of the listing.
	var (
		want       []string
		tableARNs  []string
		tableNames = []string{
			uniqueName("test-list-imports-a"),
			uniqueName("test-list-imports-b"),
			uniqueName("test-list-imports-c"),
		}
	)

	for _, name := range tableNames {
		out, err := ddb.ImportTable(ctx, importTableInput(bucket, "", name, types.InputFormatDynamodbJson, ""))
		if err != nil {
			t.Fatal(err)
		}

		t.Cleanup(func() {
			_, _ = ddb.DeleteTable(context.Background(), &dynamodb.DeleteTableInput{TableName: aws.String(name)})
		})

		want = append(want, aws.ToString(out.ImportTableDescription.ImportArn))
		tableARNs = append(tableARNs, aws.ToString(out.ImportTableDescription.TableArn))
	}

	for _, importArn := range want {
		waitForImport(t, ddb, importArn)
	}

	sort.Sort(sort.Reverse(sort.StringSlice(want)))

	var (
		got       []string
		nextToken *string
		pages     int
	)

	for {
		out, err := ddb.ListImports(ctx, &dynamodb.ListImportsInput{PageSize: aws.Int32(2), NextToken: nextToken})
		if err != nil {
			t.Fatal(err)
		}

		pages++

		for _, summary := range out.ImportSummaryList {
			for _, name := range tableNames {
				if strings.Contains(aws.ToString(summary.ImportArn), "/"+name+"/") {
					if summary.ImportStatus != types.ImportStatusCompleted || summary.InputFormat != types.InputFormatDynamodbJson {
						t.Fatalf("summary = %s %s, want COMPLETED DYNAMODB_JSON", summary.ImportStatus, summary.InputFormat)
					}

					got = append(got, aws.ToString(summary.ImportArn))
				}
			}
		}

		if nextToken = out.NextToken; nextToken == nil {
			break
		}
	}

	if strings.Join(got, ",") != strings.Join(want, ",") || pages < 2 {
		t.Fatalf("ListImports returned %v in %d pages, want %v in at least 2 pages", got, pages, want)
	}

	filtered, err := ddb.ListImports(ctx, &dynamodb.ListImportsInput{TableArn: aws.String(tableARNs[0])})
	if err != nil {
		t.Fatal(err)
	}

	if len(filtered.ImportSummaryList) != 1 || aws.ToString(filtered.ImportSummaryList[0].TableArn) != tableARNs[0] {
		t.Fatalf("ListImports for %s returned %v, want its one import", tableARNs[0], filtered.ImportSummaryList)
	}

	_, err = ddb.ListImports(ctx, &dynamodb.ListImportsInput{PageSize: aws.Int32(0)})

	golden.New(t).Assert(t.Name()+"_invalid_page_size", dynamoDBErrorSummary(t, err))

	_, err = ddb.ListImports(ctx, &dynamodb.ListImportsInput{NextToken: aws.String("not a token")})

	golden.New(t).Assert(t.Name()+"_invalid_token", dynamoDBErrorSummary(t, err))
}

// TestDynamoDB_UpdateContinuousBackups enables and disables point in time
// recovery.
func TestDynamoDB_UpdateContinuousBackups(t *testing.T) {
	ddb := newDynamoDBClient(t)
	ctx := t.Context()
	tableName := "test-update-continuous-backups"

	createSimpleStringKeyTable(t, ddb, tableName)

	ignore := golden.WithIgnoreFields("ResultMetadata", "EarliestRestorableDateTime", "LatestRestorableDateTime")

	enabled, err := ddb.UpdateContinuousBackups(ctx, &dynamodb.UpdateContinuousBackupsInput{
		TableName: aws.String(tableName),
		PointInTimeRecoverySpecification: &types.PointInTimeRecoverySpecification{
			PointInTimeRecoveryEnabled: aws.Bool(true),
			RecoveryPeriodInDays:       aws.Int32(7),
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, ignore).Assert(t.Name()+"_enabled", enabled)

	if enabled.ContinuousBackupsDescription.PointInTimeRecoveryDescription.EarliestRestorableDateTime == nil ||
		enabled.ContinuousBackupsDescription.PointInTimeRecoveryDescription.LatestRestorableDateTime == nil {
		t.Fatal("an enabled table must report its restorable window")
	}

	described, err := ddb.DescribeContinuousBackups(ctx, &dynamodb.DescribeContinuousBackupsInput{TableName: aws.String(tableName)})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, ignore).Assert(t.Name()+"_described", described)

	// Recovery that is on takes a new period.
	longer, err := ddb.UpdateContinuousBackups(ctx, &dynamodb.UpdateContinuousBackupsInput{
		TableName: aws.String(tableName),
		PointInTimeRecoverySpecification: &types.PointInTimeRecoverySpecification{
			PointInTimeRecoveryEnabled: aws.Bool(true),
			RecoveryPeriodInDays:       aws.Int32(14),
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, ignore).Assert(t.Name()+"_longer", longer)

	_, err = ddb.DescribeContinuousBackups(ctx, &dynamodb.DescribeContinuousBackupsInput{
		TableName: aws.String(tableName + "-missing"),
	})

	golden.New(t).Assert(t.Name()+"_describe_missing", dynamoDBErrorSummary(t, err))

	disabled, err := ddb.UpdateContinuousBackups(ctx, &dynamodb.UpdateContinuousBackupsInput{
		TableName:                        aws.String(tableName),
		PointInTimeRecoverySpecification: &types.PointInTimeRecoverySpecification{PointInTimeRecoveryEnabled: aws.Bool(false)},
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, ignore).Assert(t.Name()+"_disabled", disabled)

	_, err = ddb.UpdateContinuousBackups(ctx, &dynamodb.UpdateContinuousBackupsInput{
		TableName: aws.String(tableName),
		PointInTimeRecoverySpecification: &types.PointInTimeRecoverySpecification{
			PointInTimeRecoveryEnabled: aws.Bool(true),
			RecoveryPeriodInDays:       aws.Int32(36),
		},
	})

	golden.New(t).Assert(t.Name()+"_invalid_period", dynamoDBErrorSummary(t, err))

	_, err = ddb.UpdateContinuousBackups(ctx, &dynamodb.UpdateContinuousBackupsInput{
		TableName:                        aws.String("test-update-continuous-backups-missing"),
		PointInTimeRecoverySpecification: &types.PointInTimeRecoverySpecification{PointInTimeRecoveryEnabled: aws.Bool(true)},
	})

	golden.New(t).Assert(t.Name()+"_table_not_found", dynamoDBErrorSummary(t, err))
}
