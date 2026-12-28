//go:build integration

package integration

import (
	"context"
	"errors"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/docdb"
	"github.com/aws/aws-sdk-go-v2/service/neptune"
	"github.com/aws/aws-sdk-go-v2/service/rds"
	"github.com/aws/aws-sdk-go-v2/service/rds/types"
	"github.com/aws/smithy-go"
	"github.com/sivchari/golden"
)

// clusterGroupErrorCode returns the error code of err, which is "" without one.
func clusterGroupErrorCode(err error) string {
	var apiErr smithy.APIError
	if !errors.As(err, &apiErr) {
		return ""
	}

	return apiErr.ErrorCode()
}

func deleteClusterParameterGroupOnCleanup(t *testing.T, client *rds.Client, name string) {
	t.Helper()

	t.Cleanup(func() {
		_, _ = client.DeleteDBClusterParameterGroup(context.Background(), &rds.DeleteDBClusterParameterGroupInput{
			DBClusterParameterGroupName: aws.String(name),
		})
	})
}

func createClusterParameterGroup(t *testing.T, client *rds.Client, name, family string) *rds.CreateDBClusterParameterGroupOutput {
	t.Helper()

	out, err := client.CreateDBClusterParameterGroup(t.Context(), &rds.CreateDBClusterParameterGroupInput{
		DBClusterParameterGroupName: aws.String(name), DBParameterGroupFamily: aws.String(family),
		Description: aws.String("cluster group"), Tags: []types.Tag{{Key: aws.String("env"), Value: aws.String("test")}},
	})
	if err != nil {
		t.Fatal(err)
	}

	deleteClusterParameterGroupOnCleanup(t, client, name)

	return out
}

func TestRDS_DBClusterParameterGroupLifecycle(t *testing.T) {
	client := newRDSClient(t)
	ctx := t.Context()
	name := aws.String("test-cluster-pg-lifecycle")
	g := golden.New(t, golden.WithIgnoreFields("ResultMetadata"))

	// Names are stored in lowercase, whatever their case.
	g.Assert(t.Name()+"_create", createClusterParameterGroup(t, client, "Test-Cluster-PG-Lifecycle", "aurora-mysql8.0"))

	if _, err := client.ModifyDBClusterParameterGroup(ctx, &rds.ModifyDBClusterParameterGroupInput{
		DBClusterParameterGroupName: name,
		Parameters: []types.Parameter{
			rdsParameter("time_zone", "UTC", types.ApplyMethodImmediate),
			rdsParameter("binlog_format", "ROW", types.ApplyMethodPendingReboot),
		},
	}); err != nil {
		t.Fatal(err)
	}

	describeParameters := func(step string) {
		out, err := client.DescribeDBClusterParameters(ctx, &rds.DescribeDBClusterParametersInput{
			DBClusterParameterGroupName: name,
		})
		if err != nil {
			t.Fatal(err)
		}

		g.Assert(t.Name()+step, out)
	}

	describeParameters("_modified")

	if _, err := client.ResetDBClusterParameterGroup(ctx, &rds.ResetDBClusterParameterGroupInput{
		DBClusterParameterGroupName: name, ResetAllParameters: aws.Bool(false),
		Parameters: []types.Parameter{{ParameterName: aws.String("time_zone"), ApplyMethod: types.ApplyMethodImmediate}},
	}); err != nil {
		t.Fatal(err)
	}

	describeParameters("_reset")

	for step, groupName := range map[string]string{"_describe": *name, "_default": "default.aurora-mysql8.0"} {
		out, err := client.DescribeDBClusterParameterGroups(ctx, &rds.DescribeDBClusterParameterGroupsInput{
			DBClusterParameterGroupName: aws.String(groupName),
		})
		if err != nil {
			t.Fatal(err)
		}

		g.Assert(t.Name()+step, out)
	}

	arn := aws.String("arn:aws:rds:us-east-1:000000000000:cluster-pg:test-cluster-pg-lifecycle")
	if _, err := client.AddTagsToResource(ctx, &rds.AddTagsToResourceInput{
		ResourceName: arn, Tags: []types.Tag{{Key: aws.String("team"), Value: aws.String("data")}},
	}); err != nil {
		t.Fatal(err)
	}

	tags, err := client.ListTagsForResource(ctx, &rds.ListTagsForResourceInput{ResourceName: arn})
	if err != nil {
		t.Fatal(err)
	}

	g.Assert(t.Name()+"_tags", tags)
}

func TestRDS_DBClusterParameterGroupUse(t *testing.T) {
	client := newRDSClient(t)
	ctx := t.Context()
	name := aws.String("test-cluster-pg-use")
	codes := map[string]string{}

	createClusterParameterGroup(t, client, *name, "aurora-mysql8.0")

	_, err := client.CreateDBClusterParameterGroup(ctx, &rds.CreateDBClusterParameterGroupInput{
		DBClusterParameterGroupName: name, DBParameterGroupFamily: aws.String("aurora-mysql8.0"),
		Description: aws.String("again"),
	})
	codes["create again"] = clusterGroupErrorCode(err)

	_, err = client.ModifyDBClusterParameterGroup(ctx, &rds.ModifyDBClusterParameterGroupInput{
		DBClusterParameterGroupName: aws.String("default.aurora-mysql8.0"),
		Parameters:                  []types.Parameter{rdsParameter("time_zone", "UTC", types.ApplyMethodImmediate)},
	})
	codes["modify a default group"] = clusterGroupErrorCode(err)

	createCluster := func(identifier, group string) (*rds.CreateDBClusterOutput, error) {
		return client.CreateDBCluster(ctx, &rds.CreateDBClusterInput{
			DBClusterIdentifier: aws.String(identifier), Engine: aws.String("aurora-mysql"),
			EngineVersion: aws.String("8.0.mysql_aurora.3.05.2"), DBClusterParameterGroupName: aws.String(group),
			MasterUsername: aws.String("admin"), MasterUserPassword: aws.String("password123"),
		})
	}

	_, err = createCluster("test-cluster-pg-unknown", "no-such-group")
	codes["create a cluster with an unknown group"] = clusterGroupErrorCode(err)

	cluster := aws.String("test-cluster-pg-user")

	created, err := createCluster(*cluster, "TEST-CLUSTER-PG-USE")
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteDBCluster(context.Background(), &rds.DeleteDBClusterInput{
			DBClusterIdentifier: cluster, SkipFinalSnapshot: aws.Bool(true),
		})
	})

	_, err = client.ModifyDBCluster(ctx, &rds.ModifyDBClusterInput{
		DBClusterIdentifier: cluster, DBClusterParameterGroupName: aws.String("no-such-group"),
	})
	codes["move a cluster to an unknown group"] = clusterGroupErrorCode(err)

	_, err = client.DeleteDBClusterParameterGroup(ctx, &rds.DeleteDBClusterParameterGroupInput{DBClusterParameterGroupName: name})
	codes["delete a group in use"] = clusterGroupErrorCode(err)

	moved, err := client.ModifyDBCluster(ctx, &rds.ModifyDBClusterInput{
		DBClusterIdentifier: cluster, DBClusterParameterGroupName: aws.String("default.aurora-mysql8.0"),
	})
	if err != nil {
		t.Fatal(err)
	}

	_, err = client.DeleteDBClusterParameterGroup(ctx, &rds.DeleteDBClusterParameterGroupInput{DBClusterParameterGroupName: name})
	codes["delete a group no longer used"] = clusterGroupErrorCode(err)

	_, err = client.DescribeDBClusterParameters(ctx, &rds.DescribeDBClusterParametersInput{DBClusterParameterGroupName: name})
	codes["describe a deleted group"] = clusterGroupErrorCode(err)

	golden.New(t).Assert(t.Name(), map[string]any{
		"codes":   codes,
		"created": aws.ToString(created.DBCluster.DBClusterParameterGroup),
		"moved":   aws.ToString(moved.DBCluster.DBClusterParameterGroup),
	})
}

// Neptune clusters take the groups RDS holds, which AWS serves to them through
// the same API.
func TestNeptune_DBClusterParameterGroup(t *testing.T) {
	client := newNeptuneClient(t)
	ctx := t.Context()
	name := aws.String("test-neptune-cluster-pg")
	cluster := aws.String("test-neptune-cluster-pg-user")
	codes := map[string]string{}

	if _, err := client.CreateDBClusterParameterGroup(ctx, &neptune.CreateDBClusterParameterGroupInput{
		DBClusterParameterGroupName: name, DBParameterGroupFamily: aws.String("neptune1.3"),
		Description: aws.String("cluster group"),
	}); err != nil {
		t.Fatal(err)
	}

	deleteGroup := func(ctx context.Context) error {
		_, err := client.DeleteDBClusterParameterGroup(ctx, &neptune.DeleteDBClusterParameterGroupInput{
			DBClusterParameterGroupName: name,
		})

		return err
	}
	t.Cleanup(func() { _ = deleteGroup(context.Background()) })

	_, err := client.CreateDBCluster(ctx, &neptune.CreateDBClusterInput{
		DBClusterIdentifier: cluster, Engine: aws.String("neptune"),
		DBClusterParameterGroupName: aws.String("no-such-group"),
	})
	codes["create a cluster with an unknown group"] = clusterGroupErrorCode(err)

	created, err := client.CreateDBCluster(ctx, &neptune.CreateDBClusterInput{
		DBClusterIdentifier: cluster, Engine: aws.String("neptune"), DBClusterParameterGroupName: name,
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteDBCluster(context.Background(), &neptune.DeleteDBClusterInput{
			DBClusterIdentifier: cluster, SkipFinalSnapshot: aws.Bool(true),
		})
	})

	codes["delete a group in use"] = clusterGroupErrorCode(deleteGroup(ctx))

	if _, err := client.DeleteDBCluster(ctx, &neptune.DeleteDBClusterInput{
		DBClusterIdentifier: cluster, SkipFinalSnapshot: aws.Bool(true),
	}); err != nil {
		t.Fatal(err)
	}

	codes["delete a group no longer used"] = clusterGroupErrorCode(deleteGroup(ctx))

	golden.New(t).Assert(t.Name(), map[string]any{
		"codes":   codes,
		"created": aws.ToString(created.DBCluster.DBClusterParameterGroup),
	})
}

func TestDocumentDB_DBClusterParameterGroup(t *testing.T) {
	client := newDocDBClient(t)
	ctx := t.Context()
	name := aws.String("test-docdb-cluster-pg")
	cluster := aws.String("test-docdb-cluster-pg-user")
	codes := map[string]string{}

	if _, err := client.CreateDBClusterParameterGroup(ctx, &docdb.CreateDBClusterParameterGroupInput{
		DBClusterParameterGroupName: name, DBParameterGroupFamily: aws.String("docdb5.0"),
		Description: aws.String("cluster group"),
	}); err != nil {
		t.Fatal(err)
	}

	deleteGroup := func(ctx context.Context) error {
		_, err := client.DeleteDBClusterParameterGroup(ctx, &docdb.DeleteDBClusterParameterGroupInput{
			DBClusterParameterGroupName: name,
		})

		return err
	}
	t.Cleanup(func() { _ = deleteGroup(context.Background()) })

	created, err := client.CreateDBCluster(ctx, &docdb.CreateDBClusterInput{
		DBClusterIdentifier: cluster, Engine: aws.String("docdb"),
		MasterUsername: aws.String("admin"), MasterUserPassword: aws.String("password123"),
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteDBCluster(context.Background(), &docdb.DeleteDBClusterInput{
			DBClusterIdentifier: cluster, SkipFinalSnapshot: aws.Bool(true),
		})
	})

	_, err = client.ModifyDBCluster(ctx, &docdb.ModifyDBClusterInput{
		DBClusterIdentifier: cluster, DBClusterParameterGroupName: aws.String("no-such-group"),
	})
	codes["move a cluster to an unknown group"] = clusterGroupErrorCode(err)

	moved, err := client.ModifyDBCluster(ctx, &docdb.ModifyDBClusterInput{
		DBClusterIdentifier: cluster, DBClusterParameterGroupName: name,
	})
	if err != nil {
		t.Fatal(err)
	}

	codes["delete a group in use"] = clusterGroupErrorCode(deleteGroup(ctx))

	golden.New(t).Assert(t.Name(), map[string]any{
		"codes":   codes,
		"created": aws.ToString(created.DBCluster.DBClusterParameterGroup),
		"moved":   aws.ToString(moved.DBCluster.DBClusterParameterGroup),
	})
}
