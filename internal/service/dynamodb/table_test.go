package dynamodb

import (
	"sync"
	"testing"
)

// newKeyedTable creates a table with the string hash key pk.
func newKeyedTable(t *testing.T, storage *MemoryStorage, name string) *Table {
	t.Helper()

	table, err := storage.CreateTable(t.Context(), &CreateTableRequest{
		TableName:            name,
		KeySchema:            []KeySchemaElement{{AttributeName: "pk", KeyType: keyTypeHash}},
		AttributeDefinitions: []AttributeDefinition{{AttributeName: "pk", AttributeType: "S"}},
		BillingMode:          billingModePayPerRequest,
	})
	if err != nil {
		t.Fatal(err)
	}

	return table
}

// TestDescribeTable_Concurrent describes one table from several goroutines, for
// the race detector.
func TestDescribeTable_Concurrent(t *testing.T) {
	t.Parallel()

	storage := newTestStorage(t)
	newKeyedTable(t, storage, "described")

	var wg sync.WaitGroup

	for range 4 {
		wg.Go(func() {
			for range 100 {
				if _, err := storage.DescribeTable(t.Context(), "described"); err != nil {
					t.Error(err)
				}
			}
		})
	}

	wg.Wait()
}

func TestTableAnswers_KeepWhatTheyAnswered(t *testing.T) {
	t.Parallel()

	storage := newTestStorage(t)
	created := newKeyedTable(t, storage, "answered")

	const infrequent = "STANDARD_INFREQUENT_ACCESS"

	changed, err := storage.UpdateTable(t.Context(), &UpdateTableRequest{TableName: "answered", TableClass: infrequent})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := storage.UpdateTable(t.Context(), &UpdateTableRequest{TableName: "answered", TableClass: defaultTableClass}); err != nil {
		t.Fatal(err)
	}

	if created.TableClass != defaultTableClass || changed.TableClass != infrequent {
		t.Errorf("classes of the answers = %s and %s, want %s and %s",
			created.TableClass, changed.TableClass, defaultTableClass, infrequent)
	}
}

// TestDescribeTable_IDOfATableSavedWithoutOne loads a snapshot written before
// tables had an ID.
func TestDescribeTable_IDOfATableSavedWithoutOne(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	storage := NewMemoryStorage("", WithDataDir(dir))
	newKeyedTable(t, storage, "old")
	storage.Tables["old"].Table.TableID = ""

	describedID := func() string {
		got := mustCall(t, New(storage), "DescribeTable", `{"TableName":"old"}`)
		table, _ := got.body["Table"].(map[string]any)
		id, _ := table["TableId"].(string)

		return id
	}

	ids := make([]string, 0, 4)

	for range 2 {
		if err := storage.Close(); err != nil {
			t.Fatal(err)
		}

		storage = NewMemoryStorage("", WithDataDir(dir))

		ids = append(ids, describedID(), describedID())
	}

	if err := storage.Close(); err != nil {
		t.Fatal(err)
	}

	for _, id := range ids {
		if id == "" || id != ids[0] {
			t.Fatalf("table IDs over two restarts = %q, want one ID", ids)
		}
	}
}

func TestUpdateTableAndBackups_UnreadableBody(t *testing.T) {
	t.Parallel()

	svc := newHandlerService(t)

	for _, action := range []string{"UpdateTable", describeBackupsAction} {
		got := call(t, svc, action, `{"TableName":5}`)
		if kind, _ := got.body["__type"].(string); kind != "SerializationException" {
			t.Errorf("%s: answer = %d %v, want a SerializationException", action, got.status, got.body)
		}
	}
}
