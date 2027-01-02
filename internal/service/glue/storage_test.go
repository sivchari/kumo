package glue

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/sivchari/kumo/internal/storage"
)

// TestMain keeps the background flusher from ticking, so that the tests alone
// decide when a scheduled snapshot is written.
func TestMain(m *testing.M) {
	if err := os.Setenv("KUMO_PERSIST_FLUSH_INTERVAL_MS", "3600000"); err != nil {
		panic(err)
	}

	os.Exit(m.Run())
}

const arnPrefix = "arn:aws:glue:us-east-1:000000000000:"

func must(t *testing.T, err error) {
	t.Helper()

	if err != nil {
		t.Fatal(err)
	}
}

// tableNames returns the tables of the database, none when it does not exist.
func tableNames(t *testing.T, s *MemoryStorage, database string) []string {
	t.Helper()

	tables, _, err := s.GetTables(t.Context(), "", database, 0, "")

	var glueErr *Error
	if errors.As(err, &glueErr) && glueErr.Code == errEntityNotFound {
		return nil
	}

	must(t, err)

	names := []string{}
	for _, table := range tables {
		names = append(names, table.Name)
	}

	return names
}

// tagsOf returns the tags of the resource, nil when it does not exist.
func tagsOf(t *testing.T, s *MemoryStorage, resource string) map[string]string {
	t.Helper()

	tags, err := s.GetTags(t.Context(), arnPrefix+resource)

	var glueErr *Error
	if errors.As(err, &glueErr) && glueErr.Code == errEntityNotFound {
		return nil
	}

	must(t, err)

	return tags
}

// visibleState returns all that reads tell of what the restart test makes, with
// their times, as JSON. What does not exist reads as null.
func visibleState(t *testing.T, s *MemoryStorage) string {
	t.Helper()

	ctx := t.Context()
	databases, _, err := s.GetDatabases(ctx, "", 0, "")
	must(t, err)

	tables, _, _ := s.GetTables(ctx, "", "db", 0, "")
	versions, _, _ := s.GetTableVersions(ctx, "", "db", "t", 0, "")
	indexes, _ := s.GetPartitionIndexes(ctx, "", "db", "t")
	partitions, _, _ := s.GetPartitions(ctx, &GetPartitionsInput{PartitionRef: PartitionRef{DatabaseName: "db", TableName: "t"}})

	data, err := json.Marshal(map[string]any{
		"databases": databases, "tables": tables, "versions": versions, "indexes": indexes, "partitions": partitions,
		"databaseTags": tagsOf(t, s, "database/db"), "tableTags": tagsOf(t, s, "table/db/t"), "jobTags": tagsOf(t, s, "job/etl"),
	})
	must(t, err)

	return string(data)
}

// storageChange is one change of what a storage holds.
type storageChange struct {
	name  string
	apply func() error
}

// restartChanges returns the changes of the restart test, in the order they
// apply in.
func restartChanges(ctx context.Context, s *MemoryStorage) []storageChange {
	const key = "dt"

	table := &TableInput{Name: "t", PartitionKeys: []Column{{Name: key, Type: hiveDate}}}
	arn := arnPrefix + "table/db/t"
	values := []string{"2024-01-01"}

	return []storageChange{
		{"CreateDatabase", func() error {
			return s.CreateDatabase(ctx, "", &DatabaseInput{Name: "db", Tags: map[string]string{"a": "1"}})
		}},
		{"UpdateDatabase", func() error { return s.UpdateDatabase(ctx, "", "db", &DatabaseInput{Description: "new"}) }},
		{"CreateTable", func() error { return s.CreateTable(ctx, "", "db", &TableInput{Name: "t"}) }},
		{"UpdateTable", func() error { return s.UpdateTable(ctx, "", "db", table, "", false) }},
		{"CreatePartitionIndex", func() error {
			return s.CreatePartitionIndex(ctx, "", "db", "t", PartitionIndex{IndexName: "i", Keys: []string{key}})
		}},
		{"CreatePartition", func() error { return s.CreatePartition(ctx, "", "db", "t", &PartitionInput{Values: values}) }},
		{"UpdatePartition", func() error {
			return s.UpdatePartition(ctx, "", "db", "t", values, &PartitionInput{Parameters: map[string]string{"k": "v"}})
		}},
		{"DeletePartition", func() error { return s.DeletePartition(ctx, "", "db", "t", values) }},
		{"CreateJob", func() error {
			_, err := s.CreateJob(ctx, &CreateJobInput{Name: "etl", Role: "role", Command: &JobCommand{Name: "glueetl"}})

			return err
		}},
		{"TagResource", func() error { return s.TagResource(ctx, arn, map[string]string{"b": "2", "c": "3"}) }},
		{"UntagResource", func() error { return s.UntagResource(ctx, arn, []string{"b"}) }},
		{"DeletePartitionIndex", func() error { return s.DeletePartitionIndex(ctx, "", "db", "t", "i") }},
		{"DeleteTableVersion", func() error { return s.DeleteTableVersion(ctx, "", "db", "t", "0") }},
		{"DeleteTable", func() error { return s.DeleteTable(ctx, "", "db", "t") }},
		{"DeleteJob", func() error { return s.DeleteJob(ctx, "etl") }},
		{"DeleteDatabase", func() error { return s.DeleteDatabase(ctx, "", "db") }},
	}
}

// Every change is saved as it is made, so that it is not lost when kumo is
// killed, and Close saves the rest.
func TestService_ChangesSurviveRestart(t *testing.T) {
	dir := t.TempDir()
	s := NewMemoryStorage(WithDataDir(dir))
	ctx := t.Context()
	restart := func() *MemoryStorage { return NewMemoryStorage(WithDataDir(dir)) }
	before := visibleState(t, s)

	for _, change := range restartChanges(ctx, s) {
		must(t, change.apply())

		want := visibleState(t, s)
		if want == before {
			t.Fatalf("%s changed nothing that a read tells", change.name)
		}

		storage.FlushSnapshots()

		if got := visibleState(t, restart()); got != want {
			t.Errorf("after %s and a restart: %s, want %s", change.name, got, want)
		}

		before = want
	}

	// What is not flushed yet is saved by Close.
	must(t, s.CreateDatabase(ctx, "", &DatabaseInput{Name: "last"}))
	must(t, New(s).Close())

	if got := tableNames(t, restart(), "last"); got == nil {
		t.Error("the database created before Close is gone after a restart")
	}
}

// Snapshots written by earlier versions join the names of a key with a plain
// "/", keep tables of deleted databases and keep tags under each ARN.
func TestMemoryStorage_UnmarshalJSON_OldSnapshot(t *testing.T) {
	t.Parallel()

	s := NewMemoryStorage()
	must(t, s.UnmarshalJSON([]byte(`{
		"databases": {
			"default/sales": {"Name": "sales"},
			"default/sales/eu": {"Name": "sales/eu"}
		},
		"tables": {
			"default/sales/eu/t": {"Name": "t", "DatabaseName": "sales/eu"},
			"default/gone/t": {"Name": "t", "DatabaseName": "gone"}
		},
		"tags": {
			"arn:aws:glue:us-east-1:000000000000:database/sales": {"env": "test"},
			"arn:aws:glue:eu-west-1:000000000000:database/sales": {"team": "data"}
		}
	}`)))

	if got, want := tagsOf(t, s, "database/sales"), map[string]string{"env": "test", "team": "data"}; !maps.Equal(got, want) {
		t.Errorf("tags of sales = %v, want %v", got, want)
	}

	must(t, s.DeleteDatabase(t.Context(), "", "sales"))

	if _, err := s.GetTable(t.Context(), "", "sales/eu", "t"); err != nil {
		t.Errorf("GetTable of sales/eu: %v", err)
	}

	must(t, s.CreateDatabase(t.Context(), "", &DatabaseInput{Name: "gone"}))

	if got := tableNames(t, s, "gone"); !slices.Equal(got, []string{}) {
		t.Errorf("tables of a database created again = %q, want none", got)
	}
}

// oldCatalogSnapshot is a snapshot of an earlier version, with names that the
// account's catalog and lower case make one.
const oldCatalogSnapshot = `{
	"databases": {
		"000000000000/sales": {"Name": "sales", "Description": "account", "CatalogID": "000000000000"},
		"default/sales": {"Name": "sales", "Description": "lower", "CatalogID": "default"},
		"default/Sales": {"Name": "Sales", "Description": "upper", "CatalogID": "default",
			"CreateTime": "2026-01-02T03:04:05.5+09:00", "LocationURI": "s3://bucket/"},
		"default/Logs": {"Name": "Logs", "CatalogID": "default"}
	},
	"tables": {
		"default/Logs/Events": {"Name": "Events", "Description": "upper", "DatabaseName": "Logs", "CatalogID": "default"},
		"default/Logs/events": {"Name": "events", "Description": "lower", "DatabaseName": "Logs", "CatalogID": "default"},
		"default/Sales/t": {"Name": "t", "DatabaseName": "Sales", "CatalogID": "default"}
	},
	"tags": {
		"database/default/Logs": {"of": "logs"},
		"table/default/Logs/Events": {"of": "upper"},
		"database/default/sales": {"of": "lower"}
	}
}`

// Earlier versions kept what a request without a CatalogId made in a catalog of
// its own, "default", and kept names as they were sent. Nothing is lost where
// the account's catalog and lower case make two of them one.
func TestMemoryStorage_UnmarshalJSON_OldCatalogAndCase(t *testing.T) {
	t.Parallel()

	s := NewMemoryStorage()
	must(t, s.UnmarshalJSON([]byte(oldCatalogSnapshot)))

	// A snapshot of this version is not migrated again.
	data, err := s.MarshalJSON()
	must(t, err)

	s = NewMemoryStorage()
	must(t, s.UnmarshalJSON(data))

	// got holds all there is, as "catalog/database" and "catalog/database.table".
	got := map[string]string{}

	for _, catalogID := range []string{"", "default"} {
		databases, _, err := s.GetDatabases(t.Context(), catalogID, 0, "")
		must(t, err)

		for _, db := range databases {
			path := catalogID + "/" + db.Name
			got[path] = db.Description + db.LocationURI

			tables, _, err := s.GetTables(t.Context(), catalogID, db.Name, 0, "")
			must(t, err)

			for _, table := range tables {
				got[path+"."+table.Name] = table.Description + " version " + table.VersionID
			}
		}
	}

	got["tags of logs"] = fmt.Sprint(tagsOf(t, s, "database/logs"))
	got["tags of events_2"] = fmt.Sprint(tagsOf(t, s, "table/logs/events_2"))

	moved, err := s.GetTags(t.Context(), "arn:aws:glue:us-east-1:default:database/sales")
	must(t, err)

	got["tags of the moved sales"] = fmt.Sprint(moved)

	want := map[string]string{
		"/sales":                  "account",
		"/logs":                   "",
		"/logs.events":            "lower version 0",
		"/logs.events_2":          "upper version 0",
		"default/sales":           "lower",
		"default/sales_2":         "uppers3://bucket/",
		"default/sales_2.t":       " version 0",
		"tags of logs":            "map[of:logs]",
		"tags of events_2":        "map[of:upper]",
		"tags of the moved sales": "map[of:lower]",
	}
	if !maps.Equal(got, want) {
		t.Errorf("migrated = %v, want %v", got, want)
	}

	upper, err := s.GetDatabase(t.Context(), "default", "sales_2")
	must(t, err)

	if created := time.Date(2026, 1, 1, 18, 4, 5, 500_000_000, time.UTC); !upper.CreateTime.Equal(created) {
		t.Errorf("CreateTime = %v, want %v", upper.CreateTime, created)
	}
}

// An update keeps the time a database or a table was created. Requests follow one
// another within the millisecond the API answers in, so only an old time tells.
func TestMemoryStorage_UpdatesKeepCreateTime(t *testing.T) {
	t.Parallel()

	s := NewMemoryStorage()
	must(t, s.UnmarshalJSON([]byte(`{
		"format": 1,
		"databases": {"000000000000/db": {"Name": "db", "CatalogId": "000000000000", "CreateTime": 1000}},
		"tables": {"000000000000/db/t": {"Name": "t", "DatabaseName": "db", "CatalogId": "000000000000",
			"VersionId": "0", "CreateTime": 1000, "UpdateTime": 1000}}
	}`)))
	must(t, s.UpdateDatabase(t.Context(), "", "db", &DatabaseInput{Description: "new"}))
	must(t, s.UpdateTable(t.Context(), "", "db", &TableInput{Name: "t"}, "", false))

	db, err := s.GetDatabase(t.Context(), "", "db")
	must(t, err)

	table, err := s.GetTable(t.Context(), "", "db", "t")
	must(t, err)

	if db.CreateTime.Unix() != 1000 || table.CreateTime.Unix() != 1000 || table.UpdateTime.Unix() == 1000 {
		t.Errorf("CreateTime of the database %v, of the table %v, UpdateTime %v, want only the latter to move",
			db.CreateTime, table.CreateTime, table.UpdateTime)
	}
}

// A snapshot written before tables had partitions loads, and its tables take
// them.
func TestMemoryStorage_UnmarshalJSON_BeforePartitions(t *testing.T) {
	t.Parallel()

	s := NewMemoryStorage()
	must(t, s.UnmarshalJSON([]byte(`{
		"format": 1,
		"databases": {"000000000000/db": {"Name": "db", "CatalogId": "000000000000"}},
		"tables": {"000000000000/db/t": {"Name": "t", "DatabaseName": "db", "CatalogId": "000000000000",
			"VersionId": "0", "PartitionKeys": [{"Name": "day", "Type": "date"}]}},
		"partitionIndexes": {"000000000000/db/t": [{"IndexName": "i", "Keys": ["day"]}]}
	}`)))
	must(t, s.CreatePartition(t.Context(), "", "db", "t", &PartitionInput{Values: []string{"2024-01-01"}}))

	indexes, err := s.GetPartitionIndexes(t.Context(), "", "db", "t")
	must(t, err)

	if len(indexes) != 1 {
		t.Errorf("indexes of the loaded table = %v, want the one of the snapshot", indexes)
	}
}

// Requests and saves run side by side without racing. The test does not run in
// parallel with others, so that the race detector fails it and no other.
func TestMemoryStorage_ParallelUse(t *testing.T) {
	s := NewMemoryStorage()
	ctx := context.Background()
	arn := arnPrefix + "database/db"

	must(t, s.CreateDatabase(ctx, "", &DatabaseInput{Name: "db"}))
	must(t, s.TagResource(ctx, arn, map[string]string{"a": "b"}))
	must(t, s.CreateTable(ctx, "", "db", &TableInput{Name: "parts", PartitionKeys: []Column{{Name: "k", Type: hiveString}}}))

	var group sync.WaitGroup

	// What they answer is of no concern here, as the race detector judges.
	for worker := range 4 {
		name := strconv.Itoa(worker)

		group.Go(func() {
			for i := range 20 {
				item := name + "-" + strconv.Itoa(i)
				_ = s.CreateDatabase(ctx, "", &DatabaseInput{Name: item})
				_ = s.CreateTable(ctx, "", "db", &TableInput{Name: item})
				_, _ = s.CreateJob(ctx, &CreateJobInput{Name: item, Role: "role", Command: &JobCommand{Name: "glueetl"}})
				_ = s.TagResource(ctx, arn, map[string]string{item: item})
				_ = s.CreatePartition(ctx, "", "db", "parts", &PartitionInput{Values: []string{item}})
			}
		})
		group.Go(func() {
			for range 20 {
				_, _, _ = s.GetDatabases(ctx, "", 0, "")
				_, _, _ = s.GetTables(ctx, "", "db", 0, "")
				_, _, _ = s.GetPartitions(ctx, &GetPartitionsInput{PartitionRef: PartitionRef{DatabaseName: "db", TableName: "parts"}})

				// maps.Copy reads the tags where the race detector sees
				// it, which maps.Clone does not.
				tags, _ := s.GetTags(ctx, arn)
				maps.Copy(map[string]string{}, tags)

				_, _ = s.MarshalJSON()
			}
		})
	}

	group.Wait()
}
