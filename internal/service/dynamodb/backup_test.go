package dynamodb

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func newBackupTestTable(t *testing.T, m *MemoryStorage, name string) {
	t.Helper()

	_, err := m.CreateTable(t.Context(), &CreateTableRequest{
		TableName:            name,
		KeySchema:            []KeySchemaElement{{AttributeName: "pk", KeyType: keyTypeHash}},
		AttributeDefinitions: []AttributeDefinition{{AttributeName: "pk", AttributeType: "S"}},
		BillingMode:          billingModePayPerRequest,
	})
	if err != nil {
		t.Fatalf("CreateTable: %v", err)
	}
}

func putBackupTestItem(t *testing.T, m *MemoryStorage, table, pk, value string) {
	t.Helper()

	item := Item{"pk": {S: &pk}, "v": {S: &value}}

	if _, err := m.PutItem(t.Context(), table, item, false, ConditionInput{}); err != nil {
		t.Fatalf("PutItem: %v", err)
	}
}

func errorCode(t *testing.T, err error) string {
	t.Helper()

	var tErr *TableError
	if !errors.As(err, &tErr) {
		t.Fatalf("expected a TableError, got %v", err)
	}

	return tErr.Code
}

func TestBackup_SnapshotIsolatedFromLaterWrites(t *testing.T) {
	t.Parallel()

	m := NewMemoryStorage("")

	t.Cleanup(func() { _ = m.Close() })

	newBackupTestTable(t, m, "source")
	putBackupTestItem(t, m, "source", "a", "before")

	details, err := m.CreateBackup(t.Context(), "source", "snap")
	if err != nil {
		t.Fatalf("CreateBackup: %v", err)
	}

	putBackupTestItem(t, m, "source", "a", "after")
	putBackupTestItem(t, m, "source", "b", "new")

	if _, err := m.DeleteTable(t.Context(), "source"); err != nil {
		t.Fatalf("DeleteTable: %v", err)
	}

	if _, err := m.RestoreTableFromBackup(t.Context(), &RestoreTableFromBackupRequest{
		TargetTableName: "restored",
		BackupArn:       details.BackupArn,
	}); err != nil {
		t.Fatalf("RestoreTableFromBackup: %v", err)
	}

	pk := "a"

	got, err := m.GetItem(t.Context(), "restored", Item{"pk": {S: &pk}})
	if err != nil {
		t.Fatalf("GetItem: %v", err)
	}

	if v := got["v"].S; v == nil || *v != "before" {
		t.Fatalf("restored item v = %v, want before", v)
	}

	pk = "b"

	if got, _ := m.GetItem(t.Context(), "restored", Item{"pk": {S: &pk}}); len(got) != 0 {
		t.Fatalf("item written after the backup leaked into the restore: %v", got)
	}
}

func TestBackup_SurvivesRestart(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()

	m := NewMemoryStorage("", WithDataDir(dir))

	newBackupTestTable(t, m, "persisted")
	putBackupTestItem(t, m, "persisted", "a", "v1")

	details, err := m.CreateBackup(t.Context(), "persisted", "snap")
	if err != nil {
		t.Fatalf("CreateBackup: %v", err)
	}

	if err := m.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	reloaded := NewMemoryStorage("", WithDataDir(dir))

	t.Cleanup(func() { _ = reloaded.Close() })

	desc, err := reloaded.DescribeBackup(t.Context(), details.BackupArn)
	if err != nil {
		t.Fatalf("DescribeBackup after restart: %v", err)
	}

	if desc.SourceTableDetails.ItemCount != 1 {
		t.Fatalf("ItemCount = %d, want 1", desc.SourceTableDetails.ItemCount)
	}

	if _, err := reloaded.RestoreTableFromBackup(t.Context(), &RestoreTableFromBackupRequest{
		TargetTableName: "after-restart",
		BackupArn:       details.BackupArn,
	}); err != nil {
		t.Fatalf("RestoreTableFromBackup after restart: %v", err)
	}

	pk := "a"

	got, err := reloaded.GetItem(t.Context(), "after-restart", Item{"pk": {S: &pk}})
	if err != nil || got["v"].S == nil || *got["v"].S != "v1" {
		t.Fatalf("restored item after restart = %v, %v", got, err)
	}
}

func TestBackup_StableTableID(t *testing.T) {
	t.Parallel()

	m := NewMemoryStorage("")

	t.Cleanup(func() { _ = m.Close() })

	newBackupTestTable(t, m, "ids")

	first, err := m.CreateBackup(t.Context(), "ids", "one")
	if err != nil {
		t.Fatal(err)
	}

	second, err := m.CreateBackup(t.Context(), "ids", "two")
	if err != nil {
		t.Fatal(err)
	}

	d1, _ := m.DescribeBackup(t.Context(), first.BackupArn)
	d2, _ := m.DescribeBackup(t.Context(), second.BackupArn)

	if d1.SourceTableDetails.TableID == "" || d1.SourceTableDetails.TableID != d2.SourceTableDetails.TableID {
		t.Fatalf("TableId differs between backups of one table: %q vs %q",
			d1.SourceTableDetails.TableID, d2.SourceTableDetails.TableID)
	}
}

func TestCreateBackup_TableBeingDeleted(t *testing.T) {
	t.Parallel()

	m := NewMemoryStorage("")

	t.Cleanup(func() { _ = m.Close() })

	newBackupTestTable(t, m, "busy")

	m.Tables["busy"].Table.TableStatus = "DELETING"

	_, err := m.CreateBackup(t.Context(), "busy", "snap")
	if code := errorCode(t, err); code != errCodeTableInUse {
		t.Fatalf("code = %s, want %s", code, errCodeTableInUse)
	}
}

func TestResolveTableName(t *testing.T) {
	t.Parallel()

	tests := []struct {
		in, want string
	}{
		{"plain", "plain"},
		{"arn:aws:dynamodb:us-east-1:000000000000:table/with-arn", "with-arn"},
		{"arn:aws:dynamodb:us-east-1:000000000000:table/with-arn/backup/01-ab", "with-arn"},
		{"arn:aws:dynamodb:us-east-1:000000000000:other/x", "arn:aws:dynamodb:us-east-1:000000000000:other/x"},
		{"arn:broken", "arn:broken"},
	}

	for _, tt := range tests {
		if got := resolveTableName(tt.in); got != tt.want {
			t.Errorf("resolveTableName(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestListBackups_Pagination(t *testing.T) {
	t.Parallel()

	m := NewMemoryStorage("")

	t.Cleanup(func() { _ = m.Close() })

	newBackupTestTable(t, m, "paged")

	const total = 5

	for range total {
		if _, err := m.CreateBackup(t.Context(), "paged", "snap"); err != nil {
			t.Fatal(err)
		}
	}

	limit := 2

	var (
		seen   int
		cursor string
		pages  int
	)

	for {
		summaries, last, err := m.ListBackups(t.Context(), &ListBackupsRequest{
			TableName:               "paged",
			Limit:                   &limit,
			ExclusiveStartBackupArn: cursor,
		})
		if err != nil {
			t.Fatal(err)
		}

		seen += len(summaries)
		pages++

		if last == "" {
			break
		}

		cursor = last
	}

	if seen != total || pages != 3 {
		t.Fatalf("seen %d backups over %d pages, want %d over 3", seen, pages, total)
	}
}

func TestDescribeEndpoints_AddressHasNoScheme(t *testing.T) {
	t.Parallel()

	svc := New(NewMemoryStorage(""))

	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", strings.NewReader(`{}`))
	req.Header.Set("X-Amz-Target", "DynamoDB_20120810.DescribeEndpoints")

	w := httptest.NewRecorder()
	svc.DispatchAction(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", w.Code, w.Body.String())
	}

	body := w.Body.String()
	if strings.Contains(body, "http://") || !strings.Contains(body, `"CachePeriodInMinutes":1440`) {
		t.Fatalf("unexpected body: %s", body)
	}
}
