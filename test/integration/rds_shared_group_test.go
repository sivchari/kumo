//go:build integration

package integration

import (
	"context"
	"errors"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/docdb"
	"github.com/aws/aws-sdk-go-v2/service/neptune"
	"github.com/aws/aws-sdk-go-v2/service/neptune/types"
	"github.com/aws/smithy-go"
	"github.com/sivchari/golden"
)

// sharedGroupOutcome returns "ok", or the code and message of the error.
func sharedGroupOutcome(t *testing.T, err error) string {
	t.Helper()

	if err == nil {
		return "ok"
	}

	var apiErr smithy.APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("expected an API error, got %v", err)
	}

	return apiErr.ErrorCode() + ": " + apiErr.ErrorMessage()
}

// The deletes run in the order Terraform destroys: the group is refused while a
// cluster or instance names it, and goes once that is deleted.
func TestRDS_SubnetGroupOfNeptuneAndDocumentDB(t *testing.T) {
	const (
		group    = "test-shared-subnet-group"
		cluster  = "test-shared-group-cluster"
		instance = "test-shared-group-instance"
	)

	neptuneClient := newNeptuneClient(t)
	docdbClient := newDocDBClient(t)
	_, subnetIDs := createRDSTestNetwork(t, "10.120.0.0/16", "us-east-1a", "us-east-1b")
	got := map[string]string{}

	createGroup := func() {
		if _, err := neptuneClient.CreateDBSubnetGroup(t.Context(), &neptune.CreateDBSubnetGroupInput{
			DBSubnetGroupName: aws.String(group), DBSubnetGroupDescription: aws.String("shared"), SubnetIds: subnetIDs,
			Tags: []types.Tag{{Key: aws.String("owner"), Value: aws.String("neptune")}},
		}); err != nil {
			t.Fatal(err)
		}
	}

	// The name is given in another case than the one the group is stored under.
	deleteGroup := func() string {
		_, err := neptuneClient.DeleteDBSubnetGroup(t.Context(), &neptune.DeleteDBSubnetGroupInput{
			DBSubnetGroupName: aws.String("Test-Shared-Subnet-Group"),
		})

		return sharedGroupOutcome(t, err)
	}

	createGroup()

	if _, err := neptuneClient.CreateDBCluster(t.Context(), &neptune.CreateDBClusterInput{
		DBClusterIdentifier: aws.String(cluster), Engine: aws.String("neptune"), DBSubnetGroupName: aws.String(group),
	}); err != nil {
		t.Fatal(err)
	}

	got["1 while a Neptune cluster uses it"] = deleteGroup()

	if _, err := neptuneClient.DeleteDBCluster(t.Context(), &neptune.DeleteDBClusterInput{
		DBClusterIdentifier: aws.String(cluster), SkipFinalSnapshot: aws.Bool(true),
	}); err != nil {
		t.Fatal(err)
	}

	got["2 after the Neptune cluster"] = deleteGroup()

	createGroup()

	// The other clients reach the group and its tags too.
	described, err := docdbClient.DescribeDBSubnetGroups(t.Context(), &docdb.DescribeDBSubnetGroupsInput{
		DBSubnetGroupName: aws.String(group),
	})
	if err != nil {
		t.Fatal(err)
	}

	tags, err := neptuneClient.ListTagsForResource(t.Context(), &neptune.ListTagsForResourceInput{
		ResourceName: described.DBSubnetGroups[0].DBSubnetGroupArn,
	})
	if err != nil {
		t.Fatal(err)
	}

	for _, tag := range tags.TagList {
		got["0 tag"] = aws.ToString(tag.Key) + "=" + aws.ToString(tag.Value)
	}

	if _, err := docdbClient.CreateDBCluster(t.Context(), &docdb.CreateDBClusterInput{
		DBClusterIdentifier: aws.String(cluster), Engine: aws.String("docdb"), DBSubnetGroupName: aws.String(group),
		MasterUsername: aws.String("admin"), MasterUserPassword: aws.String("password123"),
	}); err != nil {
		t.Fatal(err)
	}

	got["3 while a DocumentDB cluster uses it"] = deleteGroup()

	if _, err := docdbClient.DeleteDBCluster(t.Context(), &docdb.DeleteDBClusterInput{
		DBClusterIdentifier: aws.String(cluster), SkipFinalSnapshot: aws.Bool(true),
	}); err != nil {
		t.Fatal(err)
	}

	got["4 after the DocumentDB cluster"] = deleteGroup()

	createGroup()

	// The cluster of this instance names no group, so only the instance does.
	createSharedGroupCluster(t, neptuneClient, cluster)

	if _, err := neptuneClient.CreateDBInstance(t.Context(), &neptune.CreateDBInstanceInput{
		DBInstanceIdentifier: aws.String(instance), DBInstanceClass: aws.String("db.r5.large"),
		DBClusterIdentifier: aws.String(cluster), Engine: aws.String("neptune"), DBSubnetGroupName: aws.String(group),
	}); err != nil {
		t.Fatal(err)
	}

	got["5 while a Neptune instance uses it"] = deleteGroup()

	if _, err := neptuneClient.DeleteDBInstance(t.Context(), &neptune.DeleteDBInstanceInput{
		DBInstanceIdentifier: aws.String(instance), SkipFinalSnapshot: aws.Bool(true),
	}); err != nil {
		t.Fatal(err)
	}

	got["6 after the Neptune instance"] = deleteGroup()

	deleteSharedGroupCluster(t, neptuneClient, cluster)
	golden.New(t).Assert(t.Name(), got)
}

func createSharedGroupCluster(t *testing.T, client *neptune.Client, name string) {
	t.Helper()

	if _, err := client.CreateDBCluster(t.Context(), &neptune.CreateDBClusterInput{
		DBClusterIdentifier: aws.String(name), Engine: aws.String("neptune"),
	}); err != nil {
		t.Fatal(err)
	}
}

func deleteSharedGroupCluster(t *testing.T, client *neptune.Client, name string) {
	t.Helper()

	if _, err := client.DeleteDBCluster(t.Context(), &neptune.DeleteDBClusterInput{
		DBClusterIdentifier: aws.String(name), SkipFinalSnapshot: aws.Bool(true),
	}); err != nil {
		t.Fatal(err)
	}
}

func TestRDS_ParameterGroupOfNeptune(t *testing.T) {
	const (
		group    = "test-shared-parameter-group"
		cluster  = "test-shared-parameter-cluster"
		instance = "test-shared-parameter-instance"
	)

	client := newNeptuneClient(t)
	got := map[string]string{}

	deleteGroup := func(ctx context.Context) string {
		_, err := client.DeleteDBParameterGroup(ctx, &neptune.DeleteDBParameterGroupInput{
			DBParameterGroupName: aws.String(group),
		})

		return sharedGroupOutcome(t, err)
	}

	if _, err := client.CreateDBParameterGroup(t.Context(), &neptune.CreateDBParameterGroupInput{
		DBParameterGroupName: aws.String(group), DBParameterGroupFamily: aws.String("neptune1.3"),
		Description: aws.String("shared"),
	}); err != nil {
		t.Fatal(err)
	}

	createSharedGroupCluster(t, client, cluster)

	if _, err := client.CreateDBInstance(t.Context(), &neptune.CreateDBInstanceInput{
		DBInstanceIdentifier: aws.String(instance), DBInstanceClass: aws.String("db.r5.large"),
		DBClusterIdentifier: aws.String(cluster), Engine: aws.String("neptune"),
		DBParameterGroupName: aws.String("Test-Shared-Parameter-Group"),
	}); err != nil {
		t.Fatal(err)
	}

	got["1 while a Neptune instance uses it"] = deleteGroup(t.Context())

	if _, err := client.DeleteDBInstance(t.Context(), &neptune.DeleteDBInstanceInput{
		DBInstanceIdentifier: aws.String(instance), SkipFinalSnapshot: aws.Bool(true),
	}); err != nil {
		t.Fatal(err)
	}

	got["2 after the Neptune instance"] = deleteGroup(t.Context())

	deleteSharedGroupCluster(t, client, cluster)

	golden.New(t).Assert(t.Name(), got)
}
