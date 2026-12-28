package rds

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestNewMemoryStorage_UpgradesSavedResources(t *testing.T) {
	t.Parallel()

	const snapshot = `{
		"instances": {"node": {"DBInstanceIdentifier": "node", "Engine": "aurora-mysql"}},
		"clusters": {"aurora": {"DBClusterIdentifier": "aurora", "Engine": "aurora-mysql"}}
	}`

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "rds.json"), []byte(snapshot), 0o600); err != nil {
		t.Fatal(err)
	}

	storage := NewMemoryStorage(WithDataDir(dir))

	instances, err := storage.DescribeDBInstances(t.Context(), "node")
	if err != nil {
		t.Fatal(err)
	}

	instance := instances[0]
	if !strings.HasPrefix(instance.DbiResourceID, "db-") || instance.DBClusterIdentifier != "" || instance.PromotionTier != nil {
		t.Errorf("instance = %+v, want a DbiResourceId and neither a cluster nor a promotion tier", instance)
	}

	if instance.AutoMinorVersionUpgrade == nil || !*instance.AutoMinorVersionUpgrade {
		t.Errorf("AutoMinorVersionUpgrade = %v, want true", instance.AutoMinorVersionUpgrade)
	}

	clusters, err := storage.DescribeDBClusters(t.Context(), "aurora")
	if err != nil {
		t.Fatal(err)
	}

	if got := clusters[0].EngineMode; got != engineModeProvisioned {
		t.Errorf("EngineMode = %q, want %q", got, engineModeProvisioned)
	}

	reloaded, err := NewMemoryStorage(WithDataDir(dir)).DescribeDBInstances(t.Context(), "node")
	if err != nil {
		t.Fatal(err)
	}

	if got := reloaded[0].DbiResourceID; got != instance.DbiResourceID {
		t.Errorf("DbiResourceId after another load = %q, want %q", got, instance.DbiResourceID)
	}

	if _, err := storage.DeleteDBCluster(t.Context(), "aurora", true); err != nil {
		t.Errorf("delete a saved cluster: %v", err)
	}

	assertClusterParametersSurviveRestart(t, storage, dir)
}

// assertClusterParametersSurviveRestart fails t unless a cluster parameter group
// of storage and what was changed in it are there when dir is loaded again.
func assertClusterParametersSurviveRestart(t *testing.T, storage *MemoryStorage, dir string) {
	t.Helper()

	group := &DBClusterParameterGroup{DBClusterParameterGroupName: "params"}
	if _, err := storage.CreateDBClusterParameterGroup(t.Context(), group); err != nil {
		t.Fatal(err)
	}

	changed := []Parameter{{ParameterName: "time_zone", ParameterValue: "UTC"}}
	if err := storage.ModifyDBClusterParameterGroup(t.Context(), "params", changed); err != nil {
		t.Fatal(err)
	}

	if err := storage.Close(); err != nil {
		t.Fatal(err)
	}

	kept, err := NewMemoryStorage(WithDataDir(dir)).DescribeDBClusterParameters(t.Context(), "params")
	if err != nil || !slices.Equal(kept, changed) {
		t.Errorf("parameters after a restart = %v, %v, want %v", kept, err, changed)
	}
}

// The handlers read what storage returns without its lock, while other requests
// write to the stored resources; -race reports any of it that is shared.
func TestMemoryStorage_ReturnsCopiesOfClusterMembers(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	storage := NewMemoryStorage()

	if _, err := storage.CreateDBCluster(ctx, &CreateDBClusterInput{DBClusterIdentifier: "aurora", Engine: "aurora-mysql"}); err != nil {
		t.Fatal(err)
	}

	instance, err := storage.CreateDBInstance(ctx, &CreateDBInstanceInput{
		DBInstanceIdentifier: "node", Engine: "aurora-mysql", DBClusterIdentifier: "aurora",
	})
	if err != nil {
		t.Fatal(err)
	}

	described, err := storage.DescribeDBClusters(ctx, "aurora")
	if err != nil {
		t.Fatal(err)
	}

	done := make(chan error)

	go func() {
		tier := int32(5)
		_, modifyErr := storage.ModifyDBInstance(ctx, &ModifyDBInstanceInput{
			DBInstanceIdentifier: "node", NewDBInstanceIdentifier: "renamed", PromotionTier: &tier,
		})
		done <- modifyErr
	}()

	_ = convertToXMLDBCluster(&described[0])
	_ = convertToXMLDBInstance(instance)

	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
