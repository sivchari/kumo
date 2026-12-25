package neptune

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"

	"github.com/sivchari/kumo/internal/service/rdsapi"
)

// The handlers read what storage returns without its lock, while other requests
// write to the stored resources; -race reports any of it that is shared.
func TestMemoryStorage_ReturnsCopiesWhileModifying(t *testing.T) {
	t.Parallel()

	const clusterID, instanceID = "shared", "shared-node"

	ctx := t.Context()
	storage := NewMemoryStorage()
	tags := func(value string) []Tag { return []Tag{{Key: "env", Value: value}} }

	cluster, err := storage.CreateDBCluster(ctx, &CreateDBClusterInput{
		DBClusterIdentifier: clusterID,
		Tags:                tags("dev"),
	})
	if err != nil {
		t.Fatal(err)
	}

	instance, err := storage.CreateDBInstance(ctx, &CreateDBInstanceInput{
		DBInstanceIdentifier: instanceID,
		DBClusterIdentifier:  clusterID,
		Tags:                 tags("dev"),
	})
	if err != nil {
		t.Fatal(err)
	}

	described, err := storage.DescribeDBClusters(ctx, clusterID)
	if err != nil {
		t.Fatal(err)
	}

	var wg sync.WaitGroup

	wg.Go(func() {
		port := int32(9000)
		_, clusterErr := storage.ModifyDBCluster(ctx, &ModifyDBClusterInput{
			DBClusterIdentifier: clusterID,
			EngineVersion:       "1.4.0.0",
			Port:                &port,
		})
		_, instanceErr := storage.ModifyDBInstance(ctx, &ModifyDBInstanceInput{
			DBInstanceIdentifier: instanceID,
			DBInstanceClass:      "db.r5.xlarge",
		})
		clusterTagErr := storage.AddTagsToResource(ctx, rdsapi.ARN(defaultRegion, rdsapi.ARNTypeCluster, clusterID), tags("prod"))
		instanceTagErr := storage.AddTagsToResource(ctx, rdsapi.ARN(defaultRegion, rdsapi.ARNTypeInstance, instanceID), tags("prod"))

		if err := errors.Join(clusterErr, instanceErr, clusterTagErr, instanceTagErr); err != nil {
			t.Error(err)
		}
	})

	for _, c := range []DBCluster{*cluster, described[0]} {
		_ = convertToXMLDBCluster(&c)
		_ = c.Tags[0].Value
	}

	_ = convertToXMLDBInstance(instance)
	_ = instance.Tags[0].Value

	wg.Wait()
}

func TestMemoryStorage_DeletingTheWriterPromotesAnotherMember(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	storage := NewMemoryStorage()

	if _, err := storage.CreateDBCluster(ctx, &CreateDBClusterInput{DBClusterIdentifier: "graph"}); err != nil {
		t.Fatal(err)
	}

	// The last to join has the lowest tier, so joining order alone does not
	// pick it.
	for id, tier := range []int32{0, 2, 1} {
		input := &CreateDBInstanceInput{DBInstanceIdentifier: fmt.Sprintf("node-%d", id), DBClusterIdentifier: "graph"}
		input.PromotionTier = &tier

		if _, err := storage.CreateDBInstance(ctx, input); err != nil {
			t.Fatal(err)
		}
	}

	if _, err := storage.DeleteDBInstance(ctx, "node-0", true); err != nil {
		t.Fatal(err)
	}

	clusters, err := storage.DescribeDBClusters(ctx, "graph")
	if err != nil {
		t.Fatal(err)
	}

	var writers []string

	for _, member := range clusters[0].DBClusterMembers {
		if member.IsClusterWriter {
			writers = append(writers, member.DBInstanceIdentifier)
		}
	}

	if !slices.Equal(writers, []string{"node-2"}) {
		t.Errorf("writers = %v, want node-2", writers)
	}
}

// Earlier versions left a cluster whose writer was deleted without one.
func TestNewMemoryStorage_GivesAWriterToSavedClusters(t *testing.T) {
	t.Parallel()

	const snapshot = `{
		"clusters": {"graph": {"DBClusterIdentifier": "graph", "DBClusterMembers": [{"DBInstanceIdentifier": "node"}]}},
		"instances": {"node": {"DBInstanceIdentifier": "node", "DBClusterIdentifier": "graph"}}
	}`

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "neptune.json"), []byte(snapshot), 0o600); err != nil {
		t.Fatal(err)
	}

	clusters, err := NewMemoryStorage(WithDataDir(dir)).DescribeDBClusters(t.Context(), "graph")
	if err != nil {
		t.Fatal(err)
	}

	if !clusters[0].DBClusterMembers[0].IsClusterWriter {
		t.Errorf("members = %+v, want node to be the writer", clusters[0].DBClusterMembers)
	}
}

func TestNewMemoryStorage_UpgradesSavedARNs(t *testing.T) {
	t.Parallel()

	const snapshot = `{
		"clusters": {"graph": {"DBClusterIdentifier": "graph", "DBClusterArn": "arn:aws:neptune:us-east-1:000000000000:cluster:graph"}},
		"instances": {"node": {"DBInstanceIdentifier": "node", "DBInstanceArn": "arn:aws:neptune:us-east-1:000000000000:db:node"}}
	}`

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "neptune.json"), []byte(snapshot), 0o600); err != nil {
		t.Fatal(err)
	}

	storage := NewMemoryStorage(WithDataDir(dir))

	clusters, err := storage.DescribeDBClusters(t.Context(), "graph")
	if err != nil {
		t.Fatal(err)
	}

	instances, err := storage.DescribeDBInstances(t.Context(), "node")
	if err != nil {
		t.Fatal(err)
	}

	if got, want := clusters[0].DBClusterArn, "arn:aws:rds:us-east-1:000000000000:cluster:graph"; got != want {
		t.Errorf("cluster ARN = %q, want %q", got, want)
	}

	if got, want := instances[0].DBInstanceArn, "arn:aws:rds:us-east-1:000000000000:db:node"; got != want {
		t.Errorf("instance ARN = %q, want %q", got, want)
	}
}
