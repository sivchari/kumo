//go:build integration

package integration

import (
	"context"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/neptune"
	"github.com/aws/aws-sdk-go-v2/service/rds"
	"github.com/sivchari/golden"
)

func TestRDS_DefaultDBParameterGroup(t *testing.T) {
	client := newRDSClient(t)
	ctx := t.Context()
	instance := aws.String("test-default-pg-instance")
	codes := map[string]string{}

	created, err := client.CreateDBInstance(ctx, &rds.CreateDBInstanceInput{
		DBInstanceIdentifier: instance, DBInstanceClass: aws.String("db.t3.micro"), Engine: aws.String("mysql"),
		EngineVersion: aws.String("8.0.36"), MasterUsername: aws.String("admin"),
		MasterUserPassword: aws.String("password123"), AllocatedStorage: aws.Int32(20),
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteDBInstance(context.Background(), &rds.DeleteDBInstanceInput{
			DBInstanceIdentifier: instance, SkipFinalSnapshot: aws.Bool(true),
		})
	})

	name := created.DBInstance.DBParameterGroups[0].DBParameterGroupName

	described, err := client.DescribeDBParameterGroups(ctx, &rds.DescribeDBParameterGroupsInput{DBParameterGroupName: name})
	if err != nil {
		t.Fatal(err)
	}

	parameters, err := client.DescribeDBParameters(ctx, &rds.DescribeDBParametersInput{DBParameterGroupName: name})
	if err != nil {
		t.Fatal(err)
	}

	// Naming the default group is as good as naming none.
	if _, err := client.ModifyDBInstance(ctx, &rds.ModifyDBInstanceInput{
		DBInstanceIdentifier: instance, DBParameterGroupName: name,
	}); err != nil {
		t.Fatal(err)
	}

	// The instance named the default group of its old version.
	upgraded, err := client.ModifyDBInstance(ctx, &rds.ModifyDBInstanceInput{
		DBInstanceIdentifier: instance, EngineVersion: aws.String("8.4.3"), ApplyImmediately: aws.Bool(true),
	})
	if err != nil {
		t.Fatal(err)
	}

	_, err = client.ModifyDBInstance(ctx, &rds.ModifyDBInstanceInput{
		DBInstanceIdentifier: instance, DBParameterGroupName: aws.String("no-such-group"),
	})
	codes["move an instance to an unknown group"] = clusterGroupErrorCode(err)

	_, err = client.DeleteDBParameterGroup(ctx, &rds.DeleteDBParameterGroupInput{DBParameterGroupName: name})
	codes["delete a default group"] = clusterGroupErrorCode(err)

	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name(), map[string]any{
		"instance":   created.DBInstance.DBParameterGroups,
		"upgraded":   upgraded.DBInstance.DBParameterGroups,
		"group":      described.DBParameterGroups,
		"parameters": parameters.Parameters,
		"codes":      codes,
	})
}

// Upgrading a cluster upgrades its instances, so neither keeps the default group
// of the old version.
func TestRDS_ClusterUpgradeDefaultParameterGroups(t *testing.T) {
	client := newRDSClient(t)
	ctx := t.Context()
	cluster := aws.String("test-default-pg-upgrade")
	instance := aws.String("test-default-pg-upgrade-instance")
	group := aws.String("default.aurora-postgresql15")

	if _, err := client.CreateDBCluster(ctx, &rds.CreateDBClusterInput{
		DBClusterIdentifier: cluster, Engine: aws.String("aurora-postgresql"), EngineVersion: aws.String("15.4"),
		MasterUsername: aws.String("admin"), MasterUserPassword: aws.String("password123"),
		DBClusterParameterGroupName: group,
	}); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteDBCluster(context.Background(), &rds.DeleteDBClusterInput{
			DBClusterIdentifier: cluster, SkipFinalSnapshot: aws.Bool(true),
		})
	})

	if _, err := client.CreateDBInstance(ctx, &rds.CreateDBInstanceInput{
		DBInstanceIdentifier: instance, DBClusterIdentifier: cluster, DBInstanceClass: aws.String("db.r5.large"),
		Engine: aws.String("aurora-postgresql"), DBParameterGroupName: group,
	}); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteDBInstance(context.Background(), &rds.DeleteDBInstanceInput{
			DBInstanceIdentifier: instance, SkipFinalSnapshot: aws.Bool(true),
		})
	})

	upgraded, err := client.ModifyDBCluster(ctx, &rds.ModifyDBClusterInput{
		DBClusterIdentifier: cluster, EngineVersion: aws.String("16.1"), ApplyImmediately: aws.Bool(true),
	})
	if err != nil {
		t.Fatal(err)
	}

	described, err := client.DescribeDBInstances(ctx, &rds.DescribeDBInstancesInput{DBInstanceIdentifier: instance})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t).Assert(t.Name(), map[string]any{
		"cluster":  upgraded.DBCluster.DBClusterParameterGroup,
		"instance": described.DBInstances[0].DBParameterGroups,
	})
}

// A Neptune instance takes the groups RDS holds and the default ones.
func TestNeptune_DefaultDBParameterGroup(t *testing.T) {
	client := newNeptuneClient(t)
	ctx := t.Context()
	cluster := aws.String("test-default-pg-neptune")
	instance := aws.String("test-default-pg-neptune-instance")
	codes := map[string]string{}

	if _, err := client.CreateDBCluster(ctx, &neptune.CreateDBClusterInput{
		DBClusterIdentifier: cluster, Engine: aws.String("neptune"), EngineVersion: aws.String("1.2.1.0"),
		DBClusterParameterGroupName: aws.String("default.neptune1.2"),
	}); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteDBCluster(context.Background(), &neptune.DeleteDBClusterInput{
			DBClusterIdentifier: cluster, SkipFinalSnapshot: aws.Bool(true),
		})
	})

	createInstance := func(group *string) (*neptune.CreateDBInstanceOutput, error) {
		return client.CreateDBInstance(ctx, &neptune.CreateDBInstanceInput{
			DBInstanceIdentifier: instance, DBClusterIdentifier: cluster, DBInstanceClass: aws.String("db.r5.large"),
			Engine: aws.String("neptune"), DBParameterGroupName: group,
		})
	}

	_, err := createInstance(aws.String("no-such-group"))
	codes["create an instance with an unknown group"] = clusterGroupErrorCode(err)

	created, err := createInstance(nil)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteDBInstance(context.Background(), &neptune.DeleteDBInstanceInput{
			DBInstanceIdentifier: instance, SkipFinalSnapshot: aws.Bool(true),
		})
	})

	// Name the default group of the old version, then upgrade the cluster.
	if _, err := client.ModifyDBInstance(ctx, &neptune.ModifyDBInstanceInput{
		DBInstanceIdentifier: instance, DBParameterGroupName: aws.String("default.neptune1.2"),
	}); err != nil {
		t.Fatal(err)
	}

	upgraded, err := client.ModifyDBCluster(ctx, &neptune.ModifyDBClusterInput{
		DBClusterIdentifier: cluster, EngineVersion: aws.String("1.3.0.0"), ApplyImmediately: aws.Bool(true),
	})
	if err != nil {
		t.Fatal(err)
	}

	described, err := client.DescribeDBInstances(ctx, &neptune.DescribeDBInstancesInput{DBInstanceIdentifier: instance})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t).Assert(t.Name(), map[string]any{
		"instance":          created.DBInstance.DBParameterGroups,
		"upgraded cluster":  upgraded.DBCluster.DBClusterParameterGroup,
		"upgraded instance": described.DBInstances[0].DBParameterGroups,
		"codes":             codes,
	})
}
