package documentdb

import (
	"os"
	"path/filepath"
	"testing"
)

func TestNewMemoryStorage_UpgradesSavedARNs(t *testing.T) {
	t.Parallel()

	const snapshot = `{
		"clusters": {"docs": {"DBClusterIdentifier": "docs", "DBClusterArn": "arn:aws:docdb:eu-west-1:000000000000:cluster:docs"}},
		"instances": {"node": {"DBInstanceIdentifier": "node", "DBInstanceArn": "arn:aws:docdb:eu-west-1:000000000000:db:node"}}
	}`

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "docdb.json"), []byte(snapshot), 0o600); err != nil {
		t.Fatal(err)
	}

	storage := NewMemoryStorage(WithDataDir(dir))

	clusters, err := storage.DescribeDBClusters(t.Context(), "docs")
	if err != nil {
		t.Fatal(err)
	}

	instances, err := storage.DescribeDBInstances(t.Context(), "node")
	if err != nil {
		t.Fatal(err)
	}

	if got, want := clusters[0].DBClusterArn, "arn:aws:rds:eu-west-1:000000000000:cluster:docs"; got != want {
		t.Errorf("cluster ARN = %q, want %q", got, want)
	}

	if got, want := instances[0].DBInstanceArn, "arn:aws:rds:eu-west-1:000000000000:db:node"; got != want {
		t.Errorf("instance ARN = %q, want %q", got, want)
	}
}
