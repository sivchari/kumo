//go:build integration

package integration

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/glue"
	"github.com/aws/aws-sdk-go-v2/service/glue/types"
	"github.com/sivchari/golden"
)

// createPartitionedTable creates a table partitioned by a date and an hour.
func (c glueCatalog) createPartitionedTable(t *testing.T, database, name string) {
	t.Helper()

	c.createTable(t, database, &types.TableInput{
		Name: aws.String(name),
		PartitionKeys: []types.Column{
			{Name: aws.String("dt"), Type: aws.String("date")},
			{Name: aws.String("hour"), Type: aws.String("int")},
		},
	})
}

// glueValues splits the values of a partition, written as "date/hour".
func glueValues(values string) []string {
	return strings.Split(values, "/")
}

func glueKeys(partitions ...string) []types.PartitionValueList {
	keys := []types.PartitionValueList{}
	for _, values := range partitions {
		keys = append(keys, types.PartitionValueList{Values: glueValues(values)})
	}

	return keys
}

func (c glueCatalog) createPartition(t *testing.T, database, table, values string) error {
	t.Helper()

	_, err := c.client.CreatePartition(t.Context(), &glue.CreatePartitionInput{
		CatalogId: c.id, DatabaseName: aws.String(database), TableName: aws.String(table),
		PartitionInput: &types.PartitionInput{Values: glueValues(values)},
	})

	return err
}

func (c glueCatalog) createPartitions(t *testing.T, database, table string, partitions ...string) {
	t.Helper()

	for _, values := range partitions {
		if err := c.createPartition(t, database, table, values); err != nil {
			t.Fatal(err)
		}
	}
}

func (c glueCatalog) partition(t *testing.T, database, table, values string) (*types.Partition, error) {
	t.Helper()

	out, err := c.client.GetPartition(t.Context(), &glue.GetPartitionInput{
		CatalogId: c.id, DatabaseName: aws.String(database), TableName: aws.String(table), PartitionValues: glueValues(values),
	})
	if err != nil {
		return nil, err
	}

	return out.Partition, nil
}

// partitions runs GetPartitions on the table the input does not name yet.
func (c glueCatalog) partitions(t *testing.T, input glue.GetPartitionsInput) ([]string, *string, error) {
	t.Helper()

	input.CatalogId = c.id
	if input.DatabaseName == nil {
		input.DatabaseName, input.TableName = aws.String("db"), aws.String("t")
	}

	out, err := c.client.GetPartitions(t.Context(), &input)
	if err != nil {
		return nil, nil, err
	}

	return partitionNames(out.Partitions), out.NextToken, nil
}

func partitionNames(partitions []types.Partition) []string {
	names := []string{}
	for _, partition := range partitions {
		names = append(names, strings.Join(partition.Values, "/"))
	}

	return names
}

func (c glueCatalog) deletePartition(t *testing.T, database, table, values string) error {
	t.Helper()

	_, err := c.client.DeletePartition(t.Context(), &glue.DeletePartitionInput{
		CatalogId: c.id, DatabaseName: aws.String(database), TableName: aws.String(table), PartitionValues: glueValues(values),
	})

	return err
}

func TestGlue_Partition(t *testing.T) {
	c := newGlueCatalog(t)
	ctx := t.Context()
	c.createDatabases(t, "db")
	c.createPartitionedTable(t, "db", "t")
	c.createTables(t, "db", "unpartitioned")

	start := time.Now()
	input := &types.PartitionInput{
		Values:         []string{"2024-01-01", "1"},
		LastAccessTime: aws.Time(time.Unix(1700000000, 0)),
		Parameters:     map[string]string{"rows": "10"},
		StorageDescriptor: &types.StorageDescriptor{
			Columns:  []types.Column{{Name: aws.String("id"), Type: aws.String("bigint")}},
			Location: aws.String("s3://bucket/t/dt=2024-01-01/hour=1/"),
		},
	}
	create := func(table string, input *types.PartitionInput) error {
		_, err := c.client.CreatePartition(ctx, &glue.CreatePartitionInput{
			CatalogId: c.id, DatabaseName: aws.String("db"), TableName: aws.String(table), PartitionInput: input,
		})

		return err
	}

	if err := create("t", input); err != nil {
		t.Fatal(err)
	}

	assertAPIErrorCode(t, create("t", input), "AlreadyExistsException")
	assertAPIErrorCode(t, create("missing", input), "EntityNotFoundException")
	assertAPIErrorCode(t, create("unpartitioned", input), "InvalidInputException")
	assertAPIErrorCode(t, create("unpartitioned", &types.PartitionInput{}), "InvalidInputException")
	assertAPIErrorCode(t, create("t", &types.PartitionInput{Values: []string{"2024-01-01"}}), "InvalidInputException")
	assertAPIErrorCode(t, create("t", &types.PartitionInput{Values: []string{"2024-01-01", "2", "3"}}), "InvalidInputException")

	made, err := c.partition(t, "db", "t", "2024-01-01/1")
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("CatalogId", "CreationTime")).Assert(t.Name(), made)
	assertGlueTimeSince(t, "CreationTime", made.CreationTime, start)

	update := func(values string, input *types.PartitionInput) error {
		_, err := c.client.UpdatePartition(ctx, &glue.UpdatePartitionInput{
			CatalogId: c.id, DatabaseName: aws.String("db"), TableName: aws.String("t"),
			PartitionValueList: glueValues(values), PartitionInput: input,
		})

		return err
	}

	if err := update("2024-01-01/1", &types.PartitionInput{Parameters: map[string]string{"rows": "20"}}); err != nil {
		t.Fatal(err)
	}

	updated, err := c.partition(t, "db", "t", "2024-01-01/1")
	if err != nil {
		t.Fatal(err)
	}

	// The input replaces the partition, which keeps its values and age.
	if updated.Parameters["rows"] != "20" || updated.StorageDescriptor != nil ||
		!slices.Equal(updated.Values, input.Values) || !updated.CreationTime.Equal(*made.CreationTime) {
		t.Errorf("partition after UpdatePartition = %+v", updated)
	}

	assertAPIErrorCode(t, update("2024-01-01/1", &types.PartitionInput{Values: []string{"2024-01-01", "2"}}), "InvalidInputException")
	assertAPIErrorCode(t, update("2024-01-01/2", &types.PartitionInput{}), "EntityNotFoundException")

	_, err = c.partition(t, "db", "t", "2024-01-01/2")
	assertAPIErrorCode(t, err, "EntityNotFoundException")

	_, err = c.partition(t, "db", "t", "2024-01-01")
	assertAPIErrorCode(t, err, "InvalidInputException")

	if err := c.deletePartition(t, "db", "t", "2024-01-01/1"); err != nil {
		t.Fatal(err)
	}

	assertAPIErrorCode(t, c.deletePartition(t, "db", "t", "2024-01-01/1"), "EntityNotFoundException")

	// A "/" in a value does not join it with the next one.
	for _, values := range [][]string{{"a/b", "c"}, {"a", "b/c"}} {
		if err := create("t", &types.PartitionInput{Values: values}); err != nil {
			t.Errorf("CreatePartition of %q: %v", values, err)
		}
	}

	// The partitions go with their table.
	c.createPartitions(t, "db", "t", "2024-01-01/1")

	if err := c.deleteTable(t, "db", "t"); err != nil {
		t.Fatal(err)
	}

	c.createPartitionedTable(t, "db", "t")

	if names, _, err := c.partitions(t, glue.GetPartitionsInput{}); err != nil || len(names) != 0 {
		t.Errorf("partitions of the table created again = %q, %v, want none", names, err)
	}
}

// A batch reports each entry it refuses, and is refused as a whole when it is
// too long or names no table.
func TestGlue_BatchPartitions(t *testing.T) {
	c := newGlueCatalog(t)
	ctx := t.Context()
	c.createDatabases(t, "db")
	c.createPartitionedTable(t, "db", "t")

	database, table, missing := aws.String("db"), aws.String("t"), aws.String("missing")
	inputs := func(partitions ...string) []types.PartitionInput {
		list := []types.PartitionInput{}
		for _, values := range partitions {
			list = append(list, types.PartitionInput{Values: glueValues(values)})
		}

		return list
	}
	create := func(table *string, list []types.PartitionInput) ([]types.PartitionError, error) {
		out, err := c.client.BatchCreatePartition(ctx, &glue.BatchCreatePartitionInput{
			CatalogId: c.id, DatabaseName: database, TableName: table, PartitionInputList: list,
		})
		if err != nil {
			return nil, err
		}

		return out.Errors, nil
	}
	got := map[string]any{}

	failed, err := create(table, inputs("2024-01-01/1", "2024-01-01/1", "2024-01-01", "2024-01-01/2"))
	if err != nil {
		t.Fatal(err)
	}

	got["1 create"] = failed

	_, err = create(table, inputs(slices.Repeat([]string{"2024-02-01/1"}, 101)...))
	assertAPIErrorCode(t, err, "InvalidInputException")

	_, err = create(missing, inputs("2024-01-01/1"))
	assertAPIErrorCode(t, err, "EntityNotFoundException")

	get := func(keys []types.PartitionValueList) (*glue.BatchGetPartitionOutput, error) {
		return c.client.BatchGetPartition(ctx, &glue.BatchGetPartitionInput{
			CatalogId: c.id, DatabaseName: database, TableName: table, PartitionsToGet: keys,
		})
	}

	found, err := get(glueKeys("2024-01-01/2", "2024-01-01/9", "2024-01-01/1", "2024-01-01/2"))
	if err != nil {
		t.Fatal(err)
	}

	got["2 get"] = partitionNames(found.Partitions)
	got["3 unprocessed"] = len(found.UnprocessedKeys)

	_, err = get(glueKeys("2024-01-01"))
	assertAPIErrorCode(t, err, "InvalidInputException")

	_, err = get(glueKeys(slices.Repeat([]string{"2024-01-01/1"}, 1001)...))
	assertAPIErrorCode(t, err, "InvalidInputException")

	entry := func(values string, input types.PartitionInput) types.BatchUpdatePartitionRequestEntry {
		return types.BatchUpdatePartitionRequestEntry{PartitionValueList: glueValues(values), PartitionInput: &input}
	}
	update := func(entries ...types.BatchUpdatePartitionRequestEntry) ([]types.BatchUpdatePartitionFailureEntry, error) {
		out, err := c.client.BatchUpdatePartition(ctx, &glue.BatchUpdatePartitionInput{
			CatalogId: c.id, DatabaseName: database, TableName: table, Entries: entries,
		})
		if err != nil {
			return nil, err
		}

		return out.Errors, nil
	}
	changed := types.PartitionInput{Parameters: map[string]string{"rows": "1"}}

	notUpdated, err := update(
		entry("2024-01-01/1", changed),
		entry("2024-01-01/9", changed),
		entry("2024-01-01/2", types.PartitionInput{Values: []string{"2024-01-01", "3"}}),
	)
	if err != nil {
		t.Fatal(err)
	}

	got["4 update"] = notUpdated

	updated, err := c.partition(t, "db", "t", "2024-01-01/1")
	if err != nil {
		t.Fatal(err)
	}

	got["5 updated"] = updated.Parameters

	_, err = update(slices.Repeat([]types.BatchUpdatePartitionRequestEntry{entry("2024-01-01/1", changed)}, 101)...)
	assertAPIErrorCode(t, err, "InvalidInputException")

	remove := func(keys []types.PartitionValueList) ([]types.PartitionError, error) {
		out, err := c.client.BatchDeletePartition(ctx, &glue.BatchDeletePartitionInput{
			CatalogId: c.id, DatabaseName: database, TableName: table, PartitionsToDelete: keys,
		})
		if err != nil {
			return nil, err
		}

		return out.Errors, nil
	}

	_, err = remove(glueKeys(slices.Repeat([]string{"2024-01-01/1"}, 26)...))
	assertAPIErrorCode(t, err, "InvalidInputException")

	notDeleted, err := remove(glueKeys("2024-01-01/1", "2024-01-01/9"))
	if err != nil {
		t.Fatal(err)
	}

	got["6 delete"] = notDeleted

	left, _, err := c.partitions(t, glue.GetPartitionsInput{})
	if err != nil {
		t.Fatal(err)
	}

	got["7 left"] = left

	golden.New(t, golden.WithIgnoreOrder(false)).Assert(t.Name(), got)
}

func TestGlue_GetPartitions(t *testing.T) {
	c := newGlueCatalog(t)
	c.createDatabases(t, "db")
	c.createPartitionedTable(t, "db", "t")
	c.createPartitions(t, "db", "t", "2024-01-01/2", "2024-01-01/10", "2024-01-02/2", "2024-02-01/2", "2024-02-01/23")

	list := func(input glue.GetPartitionsInput) ([]string, *string) {
		t.Helper()

		names, token, err := c.partitions(t, input)
		if err != nil {
			t.Fatal(err)
		}

		return names, token
	}
	refused := func(input glue.GetPartitionsInput, code string) {
		t.Helper()

		_, _, err := c.partitions(t, input)
		assertAPIErrorCode(t, err, code)
	}
	all, _ := list(glue.GetPartitionsInput{})
	got := map[string]any{"1 all": all}
	expression := "dt < '2024-02-01' AND hour > 9 OR dt = '2024-02-01' AND hour BETWEEN 3 AND 23"
	got["2 expression"], _ = list(glue.GetPartitionsInput{Expression: aws.String(expression)})

	first, token := list(glue.GetPartitionsInput{MaxResults: aws.Int32(2), Expression: aws.String("hour = 2")})
	rest, last := list(glue.GetPartitionsInput{MaxResults: aws.Int32(2), Expression: aws.String("hour = 2"), NextToken: token})
	got["3 pages"] = [][]string{first, rest}

	if last != nil {
		t.Errorf("token after the last page = %q", *last)
	}

	golden.New(t, golden.WithIgnoreOrder(false)).Assert(t.Name(), got)

	segmented := []string{}

	for segment := range int32(3) {
		names, _ := list(glue.GetPartitionsInput{Segment: &types.Segment{SegmentNumber: segment, TotalSegments: aws.Int32(3)}})
		segmented = append(segmented, names...)
	}

	// The segments share out the partitions: each is in one and only one.
	slices.Sort(segmented)

	if want := slices.Sorted(slices.Values(all)); !slices.Equal(segmented, want) {
		t.Errorf("partitions of the three segments = %q, want %q", segmented, want)
	}

	refused(glue.GetPartitionsInput{Expression: aws.String("hour = 'two'")}, "InvalidInputException")
	refused(glue.GetPartitionsInput{Expression: aws.String("minute = 2")}, "InvalidInputException")
	refused(glue.GetPartitionsInput{NextToken: token}, "InvalidInputException")
	refused(glue.GetPartitionsInput{MaxResults: aws.Int32(1001)}, "InvalidInputException")
	refused(glue.GetPartitionsInput{Segment: &types.Segment{SegmentNumber: 3, TotalSegments: aws.Int32(3)}}, "InvalidInputException")
	refused(glue.GetPartitionsInput{Segment: &types.Segment{TotalSegments: aws.Int32(11)}}, "InvalidInputException")
	refused(glue.GetPartitionsInput{DatabaseName: aws.String("db"), TableName: aws.String("missing")}, "EntityNotFoundException")
}

// A request without MaxResults gets 1000 partitions, the most it may ask for,
// and may leave out the columns of each.
func TestGlue_GetPartitionsDefaultPage(t *testing.T) {
	c := newGlueCatalog(t)
	c.createDatabases(t, "db")
	c.createPartitionedTable(t, "db", "t")

	inputs := []types.PartitionInput{}
	for i := range 1001 {
		inputs = append(inputs, types.PartitionInput{
			Values:            []string{"2024-01-01", fmt.Sprint(i)},
			StorageDescriptor: &types.StorageDescriptor{Columns: []types.Column{{Name: aws.String("id")}}, Location: aws.String("s3://b/")},
		})
	}

	for batch := range slices.Chunk(inputs, 100) {
		if _, err := c.client.BatchCreatePartition(t.Context(), &glue.BatchCreatePartitionInput{
			CatalogId: c.id, DatabaseName: aws.String("db"), TableName: aws.String("t"), PartitionInputList: batch,
		}); err != nil {
			t.Fatal(err)
		}
	}

	out, err := c.client.GetPartitions(t.Context(), &glue.GetPartitionsInput{
		CatalogId: c.id, DatabaseName: aws.String("db"), TableName: aws.String("t"), ExcludeColumnSchema: aws.Bool(true),
	})
	if err != nil {
		t.Fatal(err)
	}

	if len(out.Partitions) != 1000 || out.NextToken == nil {
		t.Fatalf("got %d partitions and token %v, want 1000 and one", len(out.Partitions), out.NextToken)
	}

	if sd := out.Partitions[0].StorageDescriptor; sd.Columns != nil || aws.ToString(sd.Location) != "s3://b/" {
		t.Errorf("StorageDescriptor without the column schema = %+v", sd)
	}

	kept, err := c.partition(t, "db", "t", "2024-01-01/0")
	if err != nil {
		t.Fatal(err)
	}

	if len(kept.StorageDescriptor.Columns) != 1 {
		t.Errorf("columns of the stored partition = %+v, want one", kept.StorageDescriptor.Columns)
	}
}

// Through a resource link the partitions of the target are read and changed, and
// answered under the names of the link.
func TestGlue_PartitionsThroughLinks(t *testing.T) {
	producer, consumer := newGlueCatalog(t), newGlueCatalog(t)
	producer.createDatabases(t, "shared")
	producer.createPartitionedTable(t, "shared", "t")
	consumer.createDatabases(t, "db")
	consumer.createDatabase(t, &types.DatabaseInput{
		Name:           aws.String("linked"),
		TargetDatabase: &types.DatabaseIdentifier{CatalogId: producer.id, DatabaseName: aws.String("shared")},
	})
	consumer.createTable(t, "db", &types.TableInput{
		Name:        aws.String("tl"),
		TargetTable: &types.TableIdentifier{CatalogId: producer.id, DatabaseName: aws.String("shared"), Name: aws.String("t")},
	})

	consumer.createPartitions(t, "linked", "t", "2024-01-01/1")
	consumer.createPartitions(t, "db", "tl", "2024-01-01/2")

	for _, link := range []struct{ database, table string }{{"linked", "t"}, {"db", "tl"}} {
		out, err := consumer.client.GetPartitions(t.Context(), &glue.GetPartitionsInput{
			CatalogId: consumer.id, DatabaseName: aws.String(link.database), TableName: aws.String(link.table),
		})
		if err != nil {
			t.Fatal(err)
		}

		if names := partitionNames(out.Partitions); len(names) != 2 {
			t.Errorf("partitions through %s.%s = %q, want two", link.database, link.table, names)
		}

		one, err := consumer.partition(t, link.database, link.table, "2024-01-01/1")
		if err != nil {
			t.Fatal(err)
		}

		// A database link answers the names of the database it leads to.
		want := []string{*consumer.id, "db", "tl"}
		if link.database == "linked" {
			want = []string{*producer.id, "shared", "t"}
		}

		if names := []string{aws.ToString(one.CatalogId), aws.ToString(one.DatabaseName), aws.ToString(one.TableName)}; !slices.Equal(names, want) {
			t.Errorf("partition through %s.%s is named %q, want %q", link.database, link.table, names, want)
		}
	}

	if err := consumer.deletePartition(t, "db", "tl", "2024-01-01/2"); err != nil {
		t.Fatal(err)
	}

	// Deleting the link leaves the partitions of its target.
	if err := consumer.deleteTable(t, "db", "tl"); err != nil {
		t.Fatal(err)
	}

	names, _, err := producer.partitions(t, glue.GetPartitionsInput{DatabaseName: aws.String("shared"), TableName: aws.String("t")})
	if err != nil || !slices.Equal(names, []string{"2024-01-01/1"}) {
		t.Errorf("partitions of the target = %q, %v, want the first one", names, err)
	}
}
