//go:build integration

package integration

import (
	"context"
	"errors"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/docdb"
	"github.com/aws/aws-sdk-go-v2/service/neptune"
	"github.com/aws/smithy-go"
	"github.com/sivchari/golden"
)

// sharedGroupOutcome returns "ok", or the code of the error.
func sharedGroupOutcome(t *testing.T, err error) string {
	t.Helper()

	if err == nil {
		return "ok"
	}

	var apiErr smithy.APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("expected an API error, got %v", err)
	}

	return apiErr.ErrorCode()
}

// RDS holds the groups of Neptune and DocumentDB: a group cannot be deleted
// while a cluster or instance of theirs names it, and none can name a group that
// does not exist.
func TestRDS_GroupsOfNeptuneAndDocumentDB(t *testing.T) {
	const (
		subnetGroup   = "test-shared-subnet-group"
		instanceGroup = "test-shared-parameter-group"
		neptuneGroup  = "test-shared-neptune-cluster-group"
		docdbGroup    = "test-shared-docdb-cluster-group"
		cluster       = "test-shared-group-cluster"
		instance      = "test-shared-group-instance"
	)

	ctx := t.Context()
	neptuneClient := newNeptuneClient(t)
	docdbClient := newDocDBClient(t)
	_, subnetIDs := createRDSTestNetwork(t, "10.120.0.0/16", "us-east-1a", "us-east-1b")
	got := map[string]string{}

	// Cleanups run last first: instance, cluster, then the groups.
	t.Cleanup(func() {
		ctx := context.Background()
		_, _ = neptuneClient.DeleteDBSubnetGroup(ctx, &neptune.DeleteDBSubnetGroupInput{DBSubnetGroupName: aws.String(subnetGroup)})
		_, _ = neptuneClient.DeleteDBParameterGroup(ctx, &neptune.DeleteDBParameterGroupInput{DBParameterGroupName: aws.String(instanceGroup)})
		_, _ = neptuneClient.DeleteDBClusterParameterGroup(ctx, &neptune.DeleteDBClusterParameterGroupInput{
			DBClusterParameterGroupName: aws.String(neptuneGroup),
		})
		_, _ = docdbClient.DeleteDBClusterParameterGroup(ctx, &docdb.DeleteDBClusterParameterGroupInput{
			DBClusterParameterGroupName: aws.String(docdbGroup),
		})
	})

	// Names are given in another case where AWS takes any.
	deleteSubnetGroup := func() string {
		_, err := neptuneClient.DeleteDBSubnetGroup(ctx, &neptune.DeleteDBSubnetGroupInput{
			DBSubnetGroupName: aws.String("Test-Shared-Subnet-Group"),
		})

		return sharedGroupOutcome(t, err)
	}

	if _, err := neptuneClient.CreateDBSubnetGroup(ctx, &neptune.CreateDBSubnetGroupInput{
		DBSubnetGroupName: aws.String(subnetGroup), DBSubnetGroupDescription: aws.String("shared"), SubnetIds: subnetIDs,
	}); err != nil {
		t.Fatal(err)
	}

	if _, err := neptuneClient.CreateDBParameterGroup(ctx, &neptune.CreateDBParameterGroupInput{
		DBParameterGroupName: aws.String(instanceGroup), DBParameterGroupFamily: aws.String("neptune1.3"),
		Description: aws.String("shared"),
	}); err != nil {
		t.Fatal(err)
	}

	if _, err := neptuneClient.CreateDBClusterParameterGroup(ctx, &neptune.CreateDBClusterParameterGroupInput{
		DBClusterParameterGroupName: aws.String(neptuneGroup), DBParameterGroupFamily: aws.String("neptune1.3"),
		Description: aws.String("shared"),
	}); err != nil {
		t.Fatal(err)
	}

	createNeptuneCluster := func(group string) error {
		_, err := neptuneClient.CreateDBCluster(ctx, &neptune.CreateDBClusterInput{
			DBClusterIdentifier: aws.String(cluster), Engine: aws.String("neptune"),
			DBClusterParameterGroupName: aws.String(group), DBSubnetGroupName: aws.String(subnetGroup),
		})

		return err
	}

	got["neptune: create a cluster with an unknown group"] = sharedGroupOutcome(t, createNeptuneCluster("no-such-group"))

	if err := createNeptuneCluster(neptuneGroup); err != nil {
		t.Fatal(err)
	}

	deleteNeptuneCluster := func(ctx context.Context) error {
		_, err := neptuneClient.DeleteDBCluster(ctx, &neptune.DeleteDBClusterInput{
			DBClusterIdentifier: aws.String(cluster), SkipFinalSnapshot: aws.Bool(true),
		})

		return err
	}
	t.Cleanup(func() { _ = deleteNeptuneCluster(context.Background()) })

	_, err := neptuneClient.ModifyDBCluster(ctx, &neptune.ModifyDBClusterInput{
		DBClusterIdentifier: aws.String(cluster), DBClusterParameterGroupName: aws.String("no-such-group"),
	})
	got["neptune: move a cluster to an unknown group"] = sharedGroupOutcome(t, err)

	createInstance := func(group string) error {
		_, err := neptuneClient.CreateDBInstance(ctx, &neptune.CreateDBInstanceInput{
			DBInstanceIdentifier: aws.String(instance), DBInstanceClass: aws.String("db.r5.large"),
			DBClusterIdentifier: aws.String(cluster), Engine: aws.String("neptune"), DBParameterGroupName: aws.String(group),
		})

		return err
	}

	got["neptune: create an instance with an unknown group"] = sharedGroupOutcome(t, createInstance("no-such-group"))

	if err := createInstance("Test-Shared-Parameter-Group"); err != nil {
		t.Fatal(err)
	}

	deleteInstance := func(ctx context.Context) error {
		_, err := neptuneClient.DeleteDBInstance(ctx, &neptune.DeleteDBInstanceInput{
			DBInstanceIdentifier: aws.String(instance), SkipFinalSnapshot: aws.Bool(true),
		})

		return err
	}
	t.Cleanup(func() { _ = deleteInstance(context.Background()) })

	_, err = neptuneClient.ModifyDBInstance(ctx, &neptune.ModifyDBInstanceInput{
		DBInstanceIdentifier: aws.String(instance), DBParameterGroupName: aws.String("no-such-group"),
	})
	got["neptune: move an instance to an unknown group"] = sharedGroupOutcome(t, err)

	got["neptune: delete the subnet group in use"] = deleteSubnetGroup()

	_, err = neptuneClient.DeleteDBClusterParameterGroup(ctx, &neptune.DeleteDBClusterParameterGroupInput{
		DBClusterParameterGroupName: aws.String(neptuneGroup),
	})
	got["neptune: delete the cluster parameter group in use"] = sharedGroupOutcome(t, err)

	_, err = neptuneClient.DeleteDBParameterGroup(ctx, &neptune.DeleteDBParameterGroupInput{
		DBParameterGroupName: aws.String(instanceGroup),
	})
	got["neptune: delete the parameter group in use"] = sharedGroupOutcome(t, err)

	if err := deleteInstance(ctx); err != nil {
		t.Fatal(err)
	}

	if err := deleteNeptuneCluster(ctx); err != nil {
		t.Fatal(err)
	}

	if _, err := docdbClient.CreateDBClusterParameterGroup(ctx, &docdb.CreateDBClusterParameterGroupInput{
		DBClusterParameterGroupName: aws.String(docdbGroup), DBParameterGroupFamily: aws.String("docdb5.0"),
		Description: aws.String("shared"),
	}); err != nil {
		t.Fatal(err)
	}

	createDocDBCluster := func(group string) error {
		_, err := docdbClient.CreateDBCluster(ctx, &docdb.CreateDBClusterInput{
			DBClusterIdentifier: aws.String(cluster), Engine: aws.String("docdb"), EngineVersion: aws.String("4.0.0"),
			DBClusterParameterGroupName: aws.String(group), DBSubnetGroupName: aws.String(subnetGroup),
			MasterUsername: aws.String("admin"), MasterUserPassword: aws.String("password123"),
		})

		return err
	}

	got["docdb: create a cluster with an unknown group"] = sharedGroupOutcome(t, createDocDBCluster("no-such-group"))

	if err := createDocDBCluster("default.docdb4.0"); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = docdbClient.DeleteDBCluster(context.Background(), &docdb.DeleteDBClusterInput{
			DBClusterIdentifier: aws.String(cluster), SkipFinalSnapshot: aws.Bool(true),
		})
	})

	// The default group of the old version does not stay.
	upgraded, err := docdbClient.ModifyDBCluster(ctx, &docdb.ModifyDBClusterInput{
		DBClusterIdentifier: aws.String(cluster), EngineVersion: aws.String("5.0.0"),
	})
	if err != nil {
		t.Fatal(err)
	}

	got["docdb: group after an upgrade"] = aws.ToString(upgraded.DBCluster.DBClusterParameterGroup)

	_, err = docdbClient.ModifyDBCluster(ctx, &docdb.ModifyDBClusterInput{
		DBClusterIdentifier: aws.String(cluster), DBClusterParameterGroupName: aws.String("no-such-group"),
	})
	got["docdb: move a cluster to an unknown group"] = sharedGroupOutcome(t, err)

	if _, err := docdbClient.ModifyDBCluster(ctx, &docdb.ModifyDBClusterInput{
		DBClusterIdentifier: aws.String(cluster), DBClusterParameterGroupName: aws.String(docdbGroup),
	}); err != nil {
		t.Fatal(err)
	}

	got["docdb: delete the subnet group in use"] = deleteSubnetGroup()

	_, err = docdbClient.DeleteDBClusterParameterGroup(ctx, &docdb.DeleteDBClusterParameterGroupInput{
		DBClusterParameterGroupName: aws.String(docdbGroup),
	})
	got["docdb: delete the cluster parameter group in use"] = sharedGroupOutcome(t, err)

	golden.New(t).Assert(t.Name(), got)
}
