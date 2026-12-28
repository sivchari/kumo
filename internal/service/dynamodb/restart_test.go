package dynamodb

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

const (
	testKeyTable   = "keys"
	testKeyHash    = "pk"
	testKeyMarker  = "v"
	testKeyBackup  = "backup"
	namesTableBody = `{"TableName":"t"}`
)

// restorableTimes are the answers that follow the clock.
var restorableTimes = []string{"EarliestRestorableDateTime", "LatestRestorableDateTime"}

// describedState returns what svc answers to each read.
func describedState(t *testing.T, svc *Service, reads map[string][2]string) map[string]any {
	t.Helper()

	state := make(map[string]any, len(reads))

	for name, read := range reads {
		body := mustCall(t, svc, read[0], read[1]).body

		if backups, ok := body["ContinuousBackupsDescription"].(map[string]any); ok {
			recovery, _ := backups["PointInTimeRecoveryDescription"].(map[string]any)
			for _, member := range restorableTimes {
				delete(recovery, member)
			}
		}

		state[name] = body
	}

	return state
}

// readsOfState names the reads of everything TestRestart_KeepsState writes.
func readsOfState(tableArn, backupArn string) map[string][2]string {
	return map[string][2]string{
		"table":         {"DescribeTable", namesTableBody},
		"item fe":       {getItemAction, `{"TableName":"t","Key":{"pk":{"B":"/g=="}}}`},
		"item ff":       {getItemAction, `{"TableName":"t","Key":{"pk":{"B":"/w=="}}}`},
		"its tags":      {"ListTagsOfResource", `{"ResourceArn":"` + tableArn + `"}`},
		"ttl":           {"DescribeTimeToLive", namesTableBody},
		"pitr":          {"DescribeContinuousBackups", namesTableBody},
		"nightly taken": {"DescribeBackup", `{"BackupArn":"` + backupArn + `"}`},
		"exports":       {"ListExports", `{}`},
	}
}

// Everything a client has written is answered the same after a restart.
func TestRestart_KeepsState(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	storage := NewMemoryStorage("", WithDataDir(dir))
	storage.SetObjectStore(newMemoryObjectStore(testExportBucket))
	svc := New(storage)

	created := mustCall(t, svc, "CreateTable", `{"TableName":"t","BillingMode":"PAY_PER_REQUEST",
		"KeySchema":[{"AttributeName":"pk","KeyType":"HASH"}],
		"AttributeDefinitions":[{"AttributeName":"pk","AttributeType":"B"}],
		"Tags":[{"Key":"team","Value":"platform"}]}`)
	description, _ := created.body["TableDescription"].(map[string]any)
	arn, _ := description["TableArn"].(string)

	// Binary keys that are not text stay different from each other.
	for _, key := range []string{"/g==", "/w=="} {
		mustCall(t, svc, "PutItem", `{"TableName":"t","Item":{"pk":{"B":"`+key+`"},"v":{"S":"`+key+`"}}}`)
	}

	mustCall(t, svc, "UpdateTimeToLive",
		`{"TableName":"t","TimeToLiveSpecification":{"AttributeName":"ttl","Enabled":true}}`)
	mustCall(t, svc, "UpdateContinuousBackups",
		`{"TableName":"t","PointInTimeRecoverySpecification":{"PointInTimeRecoveryEnabled":true}}`)

	backup := mustCall(t, svc, "CreateBackup", `{"TableName":"t","BackupName":"nightly"}`)
	details, _ := backup.body["BackupDetails"].(map[string]any)
	backupArn, _ := details["BackupArn"].(string)

	mustCall(t, svc, "ExportTableToPointInTime", `{"TableArn":"`+arn+`","S3Bucket":"`+testExportBucket+`"}`)
	storage.jobs.Wait()

	reads := readsOfState(arn, backupArn)
	before := describedState(t, svc, reads)

	if err := storage.Close(); err != nil {
		t.Fatal(err)
	}

	reopened := NewMemoryStorage("", WithDataDir(dir))

	t.Cleanup(func() { _ = reopened.Close() })

	svc = New(reopened)

	for name, got := range describedState(t, svc, reads) {
		if !reflect.DeepEqual(got, before[name]) {
			t.Errorf("%s after the restart = %v, want %v", name, got, before[name])
		}
	}

	mustCall(t, svc, "RestoreTableFromBackup", `{"TargetTableName":"restored","BackupArn":"`+backupArn+`"}`)

	restored := mustCall(t, svc, getItemAction, `{"TableName":"restored","Key":{"pk":{"B":"/w=="}}}`)
	if !reflect.DeepEqual(restored.body, before["item ff"]) {
		t.Errorf("restored item = %v, want %v", restored.body, before["item ff"])
	}
}

// A job that was running when the server stopped has failed, and the table it
// was creating can be used.
func TestRestart_FailsInterruptedJobs(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	m := NewMemoryStorage("", WithDataDir(dir))

	m.Tables["t"] = &tableData{Table: &Table{Name: "t", TableID: "id", TableStatus: statusCreating}, Items: map[string]Item{}}
	m.Exports["e"] = &Export{ARN: "e", Status: exportStatusInProgress}
	m.Exports["done"] = &Export{ARN: "done", Status: exportStatusCompleted}
	m.Imports["i"] = &Import{ARN: "i", Status: importStatusInProgress, TableName: "t", TableID: "id"}

	if err := m.Close(); err != nil {
		t.Fatal(err)
	}

	m = NewMemoryStorage("", WithDataDir(dir))

	t.Cleanup(func() { _ = m.Close() })

	if got := m.Exports["e"]; got.Status != exportStatusFailed || got.FailureMessage == "" || got.EndTime.IsZero() {
		t.Errorf("interrupted export = %+v, want FAILED with a message and an end time", got)
	}

	if got := m.Exports["done"]; got.Status != exportStatusCompleted {
		t.Errorf("finished export status = %s, want it left COMPLETED", got.Status)
	}

	if got := m.Imports["i"]; got.Status != importStatusFailed || got.FailureMessage == "" {
		t.Errorf("interrupted import = %+v, want FAILED with a message", got)
	}

	if got := m.Tables["t"].Table.TableStatus; got != statusActive {
		t.Errorf("table status = %s, want %s", got, statusActive)
	}
}

// writeSnapshotOfItems saves a data directory holding the given items, under
// the given names, in one table and in one backup of it.
func writeSnapshotOfItems(t *testing.T, hashType string, items map[string]Item) string {
	t.Helper()

	table := &Table{
		Name:                 testKeyTable,
		KeySchema:            []KeySchemaElement{{AttributeName: testKeyHash, KeyType: keyTypeHash}},
		AttributeDefinitions: []AttributeDefinition{{AttributeName: testKeyHash, AttributeType: hashType}},
		TableStatus:          statusActive,
	}

	data, err := json.Marshal(&MemoryStorage{
		Tables:  map[string]*tableData{testKeyTable: {Table: table, Items: items}},
		Backups: map[string]*Backup{testKeyBackup: {ARN: testKeyBackup, Name: "nightly", Source: table, Items: items}},
	})
	if err != nil {
		t.Fatalf("Marshal() error = %v", err)
	}

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "dynamodb.json"), data, 0o600); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}

	return dir
}

func TestRestart_LoadsBinaryKeysOfEarlierVersion(t *testing.T) {
	t.Parallel()

	// Earlier versions named an item "B:" followed by the bytes of its key.
	dir := writeSnapshotOfItems(t, "B", map[string]Item{
		"B:\xfe": {testKeyHash: {B: []byte{0xfe}}, testKeyMarker: {S: new("fe")}},
		"B:\xff": {testKeyHash: {B: []byte{0xff}}, testKeyMarker: {S: new("ff")}},
		"B:a":    {testKeyHash: {B: []byte("a")}, testKeyMarker: {S: new("a")}},
	})

	s := NewMemoryStorage("", WithDataDir(dir))

	t.Cleanup(func() { _ = s.Close() })

	for key, want := range map[byte]string{0xfe: "fe", 0xff: "ff", 'a': "a"} {
		item, err := s.GetItem(t.Context(), testKeyTable, Item{testKeyHash: {B: []byte{key}}})
		if err != nil || item[testKeyMarker].S == nil || *item[testKeyMarker].S != want {
			t.Errorf("item %#x = %v, %v, want %q", key, item, err, want)
		}
	}

	if got := len(s.Backups[testKeyBackup].Items); got != 3 {
		t.Errorf("backup holds %d items, want 3", got)
	}
}
