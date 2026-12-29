//go:build integration

package integration

import (
	"context"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/rds"
	"github.com/aws/aws-sdk-go-v2/service/rds/types"
	"github.com/sivchari/golden"
)

func TestRDS_StopAndRebootDBInstance(t *testing.T) {
	client := newRDSClient(t)
	ctx := t.Context()

	instanceID, snapshotID := "test-stop-instance", "test-stop-instance-snapshot"

	deleteRDSSnapshotOnCleanup(t, client, snapshotID)
	createRDSInstanceForDelete(t, client, instanceID, "")

	stop := func(snapshot string) (*rds.StopDBInstanceOutput, error) {
		return client.StopDBInstance(ctx, &rds.StopDBInstanceInput{
			DBInstanceIdentifier: aws.String(instanceID), DBSnapshotIdentifier: aws.String(snapshot),
		})
	}
	reboot := func(id string, failover bool) (*rds.RebootDBInstanceOutput, error) {
		return client.RebootDBInstance(ctx, &rds.RebootDBInstanceInput{
			DBInstanceIdentifier: aws.String(id), ForceFailover: aws.Bool(failover),
		})
	}

	_, invalidNameErr := stop("two--hyphens")
	_, failoverErr := reboot(instanceID, true)
	_, unknownErr := reboot("test-stop-unknown-instance", false)

	rebooted, err := reboot(instanceID, false)
	if err != nil {
		t.Fatalf("failed to reboot: %v", err)
	}

	stopped, err := stop(snapshotID)
	if err != nil {
		t.Fatalf("failed to stop: %v", err)
	}

	_, stoppedRebootErr := reboot(instanceID, false)

	snapshots, err := client.DescribeDBSnapshots(ctx, &rds.DescribeDBSnapshotsInput{DBSnapshotIdentifier: aws.String(snapshotID)})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := client.StartDBInstance(ctx, &rds.StartDBInstanceInput{DBInstanceIdentifier: aws.String(instanceID)}); err != nil {
		t.Fatalf("failed to start: %v", err)
	}

	// A stop that cannot take its snapshot stops nothing.
	_, takenNameErr := stop(snapshotID)

	described, err := client.DescribeDBInstances(ctx, &rds.DescribeDBInstancesInput{DBInstanceIdentifier: aws.String(instanceID)})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t).Assert(t.Name(), map[string]any{
		"invalid_name":   rdsErrorOf(t, invalidNameErr),
		"failover":       rdsErrorOf(t, failoverErr),
		"unknown":        rdsErrorOf(t, unknownErr),
		"rebooted":       rebooted.DBInstance.DBInstanceStatus,
		"stopped":        stopped.DBInstance.DBInstanceStatus,
		"stopped_reboot": rdsErrorOf(t, stoppedRebootErr),
		"snapshot_of":    snapshots.DBSnapshots[0].DBInstanceIdentifier,
		"snapshot_tags":  snapshots.DBSnapshots[0].TagList,
		"taken_name":     rdsErrorOf(t, takenNameErr),
		"after":          described.DBInstances[0].DBInstanceStatus,
	})
}

// A cluster alone stops and starts its instances, and while it is stopped
// neither it nor they change.
func TestRDS_StopAndStartDBCluster(t *testing.T) {
	client := newRDSClient(t)
	ctx := t.Context()

	clusterID, instanceID, otherID := "test-stop-cluster", "test-stop-cluster-writer", "test-stop-mysql-cluster"

	createRDSClusterForDelete(t, client, clusterID)
	createRDSInstanceForDelete(t, client, instanceID, clusterID)

	if _, err := client.CreateDBCluster(ctx, &rds.CreateDBClusterInput{
		DBClusterIdentifier: aws.String(otherID), Engine: aws.String("mysql"),
	}); err != nil {
		t.Fatalf("failed to create cluster: %v", err)
	}

	// Cleanups run last first, and only a started cluster gives up its instance.
	t.Cleanup(func() {
		_, _ = client.StartDBCluster(context.Background(), &rds.StartDBClusterInput{DBClusterIdentifier: aws.String(clusterID)})
		_, _ = client.DeleteDBCluster(context.Background(), &rds.DeleteDBClusterInput{DBClusterIdentifier: aws.String(otherID), SkipFinalSnapshot: aws.Bool(true)})
	})

	stopCluster := func(id string) error {
		_, err := client.StopDBCluster(ctx, &rds.StopDBClusterInput{DBClusterIdentifier: aws.String(id)})

		return err
	}
	startCluster := func() error {
		_, err := client.StartDBCluster(ctx, &rds.StartDBClusterInput{DBClusterIdentifier: aws.String(clusterID)})

		return err
	}
	status := func() map[string]*string {
		clusters, err := client.DescribeDBClusters(ctx, &rds.DescribeDBClustersInput{DBClusterIdentifier: aws.String(clusterID)})
		if err != nil {
			t.Fatal(err)
		}

		instances, err := client.DescribeDBInstances(ctx, &rds.DescribeDBInstancesInput{DBInstanceIdentifier: aws.String(instanceID)})
		if err != nil {
			t.Fatal(err)
		}

		return map[string]*string{"cluster": clusters.DBClusters[0].Status, "instance": instances.DBInstances[0].DBInstanceStatus}
	}

	_, stopMemberErr := client.StopDBInstance(ctx, &rds.StopDBInstanceInput{DBInstanceIdentifier: aws.String(instanceID)})
	startRunningErr := startCluster()
	notAuroraErr := stopCluster(otherID)
	unknownErr := stopCluster("test-stop-unknown-cluster")

	if err := stopCluster(clusterID); err != nil {
		t.Fatalf("failed to stop the cluster: %v", err)
	}

	stopped := status()
	stopAgainErr := stopCluster(clusterID)
	_, startMemberErr := client.StartDBInstance(ctx, &rds.StartDBInstanceInput{DBInstanceIdentifier: aws.String(instanceID)})
	_, modifyClusterErr := client.ModifyDBCluster(ctx, &rds.ModifyDBClusterInput{
		DBClusterIdentifier: aws.String(clusterID), BackupRetentionPeriod: aws.Int32(2),
	})
	_, modifyInstanceErr := client.ModifyDBInstance(ctx, &rds.ModifyDBInstanceInput{
		DBInstanceIdentifier: aws.String(instanceID), DBInstanceClass: aws.String("db.t3.small"),
	})
	_, addInstanceErr := client.CreateDBInstance(ctx, &rds.CreateDBInstanceInput{
		DBInstanceIdentifier: aws.String("test-stop-cluster-reader"), DBInstanceClass: aws.String("db.t3.micro"),
		Engine: aws.String("aurora-mysql"), DBClusterIdentifier: aws.String(clusterID),
	})
	_, deleteInstanceErr := client.DeleteDBInstance(ctx, &rds.DeleteDBInstanceInput{DBInstanceIdentifier: aws.String(instanceID)})
	_, deleteClusterErr := client.DeleteDBCluster(ctx, &rds.DeleteDBClusterInput{
		DBClusterIdentifier: aws.String(clusterID), SkipFinalSnapshot: aws.Bool(true),
	}, withRDSFormParam("DeleteDBInstances", "true"))
	_, snapshotErr := client.CreateDBClusterSnapshot(ctx, &rds.CreateDBClusterSnapshotInput{
		DBClusterIdentifier: aws.String(clusterID), DBClusterSnapshotIdentifier: aws.String("test-stop-cluster-snapshot"),
	})

	if err := startCluster(); err != nil {
		t.Fatalf("failed to start the cluster: %v", err)
	}

	golden.New(t).Assert(t.Name(), map[string]any{
		"stop_member":     rdsErrorOf(t, stopMemberErr),
		"start_running":   rdsErrorOf(t, startRunningErr),
		"not_aurora":      rdsErrorOf(t, notAuroraErr),
		"unknown":         rdsErrorOf(t, unknownErr),
		"stopped":         stopped,
		"stop_again":      rdsErrorOf(t, stopAgainErr),
		"start_member":    rdsErrorOf(t, startMemberErr),
		"modify_cluster":  rdsErrorOf(t, modifyClusterErr),
		"modify_instance": rdsErrorOf(t, modifyInstanceErr),
		"add_instance":    rdsErrorOf(t, addInstanceErr),
		"delete_instance": rdsErrorOf(t, deleteInstanceErr),
		"delete_cluster":  rdsErrorOf(t, deleteClusterErr),
		"snapshot":        rdsErrorOf(t, snapshotErr),
		"started":         status(),
	})
}

func TestRDS_CreateDBClusterSnapshot(t *testing.T) {
	client := newRDSClient(t)
	ctx := t.Context()

	clusterID, snapshotID, taggedID := "test-manual-snapshot-cluster", "test-manual-snapshot", "test-manual-snapshot-tagged"

	deleteRDSClusterSnapshotOnCleanup(t, client, snapshotID)
	deleteRDSClusterSnapshotOnCleanup(t, client, taggedID)
	createRDSClusterForDelete(t, client, clusterID)

	create := func(cluster, snapshot string, tags ...types.Tag) (*rds.CreateDBClusterSnapshotOutput, error) {
		return client.CreateDBClusterSnapshot(ctx, &rds.CreateDBClusterSnapshotInput{
			DBClusterIdentifier: aws.String(cluster), DBClusterSnapshotIdentifier: aws.String(snapshot), Tags: tags,
		})
	}

	created, err := create(clusterID, snapshotID)
	if err != nil {
		t.Fatalf("failed to create the snapshot: %v", err)
	}
	golden.New(t, golden.WithIgnoreFields(rdsSnapshotIgnore...)).Assert(t.Name()+"_create", created)

	tagged, err := create(clusterID, taggedID,
		types.Tag{Key: aws.String("kind"), Value: aws.String("auto")}, types.Tag{Key: aws.String("kind"), Value: aws.String("manual")})
	if err != nil {
		t.Fatalf("failed to create the tagged snapshot: %v", err)
	}

	_, takenErr := create(clusterID, snapshotID)
	_, unknownErr := create("test-manual-snapshot-unknown", "test-manual-snapshot-other")
	_, invalidErr := create(clusterID, "two--hyphens")

	described, err := client.DescribeDBClusterSnapshots(ctx, &rds.DescribeDBClusterSnapshotsInput{DBClusterIdentifier: aws.String(clusterID)})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t).Assert(t.Name()+"_more", map[string]any{
		"tags":      tagged.DBClusterSnapshot.TagList,
		"taken":     rdsErrorOf(t, takenErr),
		"unknown":   rdsErrorOf(t, unknownErr),
		"invalid":   rdsErrorOf(t, invalidErr),
		"described": len(described.DBClusterSnapshots),
	})
}
