package glue

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"slices"
	"strconv"
	"sync"
	"testing"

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

// Every change is saved as it is made, so that it is not lost when kumo is
// killed, and Close saves the rest.
func TestService_ChangesSurviveRestart(t *testing.T) {
	dir := t.TempDir()
	s := NewMemoryStorage(WithDataDir(dir))
	ctx := t.Context()
	restart := func() *MemoryStorage { return NewMemoryStorage(WithDataDir(dir)) }

	// saved returns what a server started after the change reads.
	saved := func() *MemoryStorage {
		storage.FlushSnapshots()

		return restart()
	}
	check := func(change string, got, want any) {
		t.Helper()

		gotJSON, err := json.Marshal(got)
		must(t, err)

		wantJSON, err := json.Marshal(want)
		must(t, err)

		if !bytes.Equal(gotJSON, wantJSON) {
			t.Errorf("after %s and a restart: %s, want %s", change, gotJSON, wantJSON)
		}
	}
	jobExists := func(s *MemoryStorage) bool { return tagsOf(t, s, "job/etl") != nil }

	must(t, s.CreateDatabase(ctx, "", &DatabaseInput{Name: "db", Tags: map[string]string{"a": "1"}}))
	check("CreateDatabase", tagsOf(t, saved(), "database/db"), map[string]string{"a": "1"})

	must(t, s.CreateTable(ctx, "", "db", &TableInput{Name: "t"}))
	check("CreateTable", tableNames(t, saved(), "db"), []string{"t"})

	_, err := s.CreateJob(ctx, &CreateJobInput{Name: "etl", Role: "role"})
	must(t, err)
	check("CreateJob", jobExists(saved()), true)

	must(t, s.TagResource(ctx, arnPrefix+"table/db/t", map[string]string{"b": "2", "c": "3"}))
	check("TagResource", tagsOf(t, saved(), "table/db/t"), map[string]string{"b": "2", "c": "3"})

	must(t, s.UntagResource(ctx, arnPrefix+"table/db/t", []string{"b"}))
	check("UntagResource", tagsOf(t, saved(), "table/db/t"), map[string]string{"c": "3"})

	must(t, s.DeleteTable(ctx, "", "db", "t"))
	check("DeleteTable", tableNames(t, saved(), "db"), []string{})

	must(t, s.DeleteJob(ctx, "etl"))
	check("DeleteJob", jobExists(saved()), false)

	must(t, s.DeleteDatabase(ctx, "", "db"))
	check("DeleteDatabase", tableNames(t, saved(), "db"), nil)

	// What is not flushed yet is saved by Close.
	must(t, s.CreateDatabase(ctx, "", &DatabaseInput{Name: "last"}))
	must(t, New(s).Close())
	check("Close", tableNames(t, restart(), "last"), []string{})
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

// Requests and saves run side by side without racing. The test does not run in
// parallel with others, so that the race detector fails it and no other.
func TestMemoryStorage_ParallelUse(t *testing.T) {
	s := NewMemoryStorage()
	ctx := context.Background()
	arn := arnPrefix + "database/db"

	must(t, s.CreateDatabase(ctx, "", &DatabaseInput{Name: "db"}))
	must(t, s.TagResource(ctx, arn, map[string]string{"a": "b"}))

	var group sync.WaitGroup

	// What they answer is of no concern here, as the race detector judges.
	for worker := range 4 {
		name := strconv.Itoa(worker)

		group.Go(func() {
			for i := range 20 {
				item := name + "-" + strconv.Itoa(i)
				_ = s.CreateDatabase(ctx, "", &DatabaseInput{Name: item})
				_ = s.CreateTable(ctx, "", "db", &TableInput{Name: item})
				_, _ = s.CreateJob(ctx, &CreateJobInput{Name: item, Role: "role"})
				_ = s.TagResource(ctx, arn, map[string]string{item: item})
			}
		})
		group.Go(func() {
			for range 20 {
				_, _, _ = s.GetDatabases(ctx, "", 0, "")
				_, _, _ = s.GetTables(ctx, "", "db", 0, "")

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
