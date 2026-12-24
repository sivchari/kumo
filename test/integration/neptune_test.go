//go:build integration

package integration

import (
	"context"
	"errors"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/neptune"
	"github.com/aws/aws-sdk-go-v2/service/neptune/types"
	"github.com/aws/aws-sdk-go-v2/service/rds"
	"github.com/sivchari/golden"
)

func newNeptuneClient(t *testing.T) *neptune.Client {
	t.Helper()

	return neptune.NewFromConfig(awsConfig(t), func(o *neptune.Options) {
		o.BaseEndpoint = aws.String(testEndpoint())
	})
}

func TestNeptune_CreateAndDeleteDBCluster(t *testing.T) {
	client := newNeptuneClient(t)
	ctx := t.Context()

	clusterID := "test-neptune-cluster"

	createResult, err := client.CreateDBCluster(ctx, &neptune.CreateDBClusterInput{
		DBClusterIdentifier: aws.String(clusterID),
		Engine:              aws.String("neptune"),
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteDBCluster(context.Background(), &neptune.DeleteDBClusterInput{
			DBClusterIdentifier: aws.String(clusterID),
			SkipFinalSnapshot:   aws.Bool(true),
		})
	})

	g := golden.New(t, golden.WithIgnoreFields("DBClusterArn", "DbClusterResourceId", "ClusterCreateTime", "Endpoint", "ReaderEndpoint", "AllocatedStorage", "AvailabilityZones", "BackupRetentionPeriod", "Port", "ResultMetadata"))
	g.Assert(t.Name()+"_create", createResult)

	// Describe cluster.
	descResult, err := client.DescribeDBClusters(ctx, &neptune.DescribeDBClustersInput{
		DBClusterIdentifier: aws.String(clusterID),
	})
	if err != nil {
		t.Fatal(err)
	}
	g.Assert(t.Name()+"_describe", descResult)

	// Delete cluster.
	_, err = client.DeleteDBCluster(ctx, &neptune.DeleteDBClusterInput{
		DBClusterIdentifier: aws.String(clusterID),
		SkipFinalSnapshot:   aws.Bool(true),
	})
	if err != nil {
		t.Fatal(err)
	}

	// Verify cluster is deleted.
	_, err = client.DescribeDBClusters(ctx, &neptune.DescribeDBClustersInput{
		DBClusterIdentifier: aws.String(clusterID),
	})
	if err == nil {
		t.Error("expected error after delete")
	}
}

func TestNeptune_CreateAndDeleteDBInstance(t *testing.T) {
	client := newNeptuneClient(t)
	ctx := t.Context()

	clusterID := "test-neptune-cluster-for-instance"
	instanceID := "test-neptune-instance"

	// Create cluster first.
	_, err := client.CreateDBCluster(ctx, &neptune.CreateDBClusterInput{
		DBClusterIdentifier: aws.String(clusterID),
		Engine:              aws.String("neptune"),
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteDBInstance(context.Background(), &neptune.DeleteDBInstanceInput{
			DBInstanceIdentifier: aws.String(instanceID),
			SkipFinalSnapshot:    aws.Bool(true),
		})
		_, _ = client.DeleteDBCluster(context.Background(), &neptune.DeleteDBClusterInput{
			DBClusterIdentifier: aws.String(clusterID),
			SkipFinalSnapshot:   aws.Bool(true),
		})
	})

	// Create instance in cluster.
	createResult, err := client.CreateDBInstance(ctx, &neptune.CreateDBInstanceInput{
		DBInstanceIdentifier: aws.String(instanceID),
		DBInstanceClass:      aws.String("db.r5.large"),
		Engine:               aws.String("neptune"),
		DBClusterIdentifier:  aws.String(clusterID),
	})
	if err != nil {
		t.Fatal(err)
	}

	g := golden.New(t, golden.WithIgnoreFields("DBInstanceArn", "DbiResourceId", "InstanceCreateTime", "Address", "AllocatedStorage", "BackupRetentionPeriod", "AvailabilityZone", "Port", "ResultMetadata"))
	g.Assert(t.Name()+"_create", createResult)

	// Describe instance.
	descResult, err := client.DescribeDBInstances(ctx, &neptune.DescribeDBInstancesInput{
		DBInstanceIdentifier: aws.String(instanceID),
	})
	if err != nil {
		t.Fatal(err)
	}
	g.Assert(t.Name()+"_describe", descResult)
}

func TestNeptune_ResourceTags(t *testing.T) {
	client := newNeptuneClient(t)
	ctx := t.Context()

	clusterID := "test-neptune-tags-cluster"
	instanceID := "test-neptune-tags-instance"

	t.Cleanup(func() {
		_, _ = client.DeleteDBInstance(context.Background(), &neptune.DeleteDBInstanceInput{DBInstanceIdentifier: aws.String(instanceID)})
		_, _ = client.DeleteDBCluster(context.Background(), &neptune.DeleteDBClusterInput{DBClusterIdentifier: aws.String(clusterID), SkipFinalSnapshot: aws.Bool(true)})
	})

	cluster, err := client.CreateDBCluster(ctx, &neptune.CreateDBClusterInput{
		DBClusterIdentifier: aws.String(clusterID),
		Engine:              aws.String("neptune"),
		Tags:                []types.Tag{{Key: aws.String("tier"), Value: aws.String("1")}},
	})
	if err != nil {
		t.Fatalf("failed to create cluster: %v", err)
	}

	instance, err := client.CreateDBInstance(ctx, &neptune.CreateDBInstanceInput{
		DBInstanceIdentifier: aws.String(instanceID),
		DBInstanceClass:      aws.String("db.r5.large"),
		Engine:               aws.String("neptune"),
		DBClusterIdentifier:  aws.String(clusterID),
		Tags:                 []types.Tag{{Key: aws.String("tier"), Value: aws.String("2")}},
	})
	if err != nil {
		t.Fatalf("failed to create instance: %v", err)
	}

	g := golden.New(t, golden.WithIgnoreFields("ResultMetadata"))

	list := func(name, arn string) {
		t.Helper()

		out, err := client.ListTagsForResource(ctx, &neptune.ListTagsForResourceInput{ResourceName: aws.String(arn)})
		if err != nil {
			t.Fatalf("failed to list tags: %v", err)
		}

		g.Assert(t.Name()+"_"+name, out)
	}

	resources := map[string]string{
		"cluster":  aws.ToString(cluster.DBCluster.DBClusterArn),
		"instance": aws.ToString(instance.DBInstance.DBInstanceArn),
	}

	for _, kind := range []string{"cluster", "instance"} {
		arn := resources[kind]
		list(kind+"_created", arn)

		added, err := client.AddTagsToResource(ctx, &neptune.AddTagsToResourceInput{
			ResourceName: aws.String(arn),
			Tags: []types.Tag{
				{Key: aws.String("tier"), Value: aws.String("3")},
				{Key: aws.String("owner"), Value: aws.String("true")},
			},
		})
		if err != nil {
			t.Fatalf("failed to add tags: %v", err)
		}

		g.Assert(t.Name()+"_"+kind+"_add", added)
		list(kind+"_added", arn)

		removed, err := client.RemoveTagsFromResource(ctx, &neptune.RemoveTagsFromResourceInput{
			ResourceName: aws.String(arn),
			TagKeys:      []string{"tier", "absent"},
		})
		if err != nil {
			t.Fatalf("failed to remove tags: %v", err)
		}

		g.Assert(t.Name()+"_"+kind+"_remove", removed)
		list(kind+"_removed", arn)
	}

	// A client naming RDS reaches the tags of a Neptune resource, as on AWS.
	viaRDS, err := newRDSClient(t).ListTagsForResource(ctx, &rds.ListTagsForResourceInput{ResourceName: aws.String(resources["cluster"])})
	if err != nil {
		t.Fatalf("failed to list tags with the rds client: %v", err)
	}

	g.Assert(t.Name()+"_cluster_via_rds", viaRDS)
}

func TestNeptune_ResourceTagErrors(t *testing.T) {
	client := newNeptuneClient(t)
	ctx := t.Context()

	const missingARN = "arn:aws:rds:us-east-1:000000000000:cluster:test-neptune-tags-missing"

	tags := []types.Tag{{Key: aws.String("owner"), Value: aws.String("kumo")}}

	add := func(arn string, tags []types.Tag) error {
		_, err := client.AddTagsToResource(ctx, &neptune.AddTagsToResourceInput{ResourceName: aws.String(arn), Tags: tags})

		return err
	}
	list := func(arn string) error {
		_, err := client.ListTagsForResource(ctx, &neptune.ListTagsForResourceInput{ResourceName: aws.String(arn)})

		return err
	}
	remove := func(arn string, keys []string) error {
		_, err := client.RemoveTagsFromResource(ctx, &neptune.RemoveTagsFromResourceInput{ResourceName: aws.String(arn), TagKeys: keys})

		return err
	}

	golden.New(t).Assert(t.Name(), map[string]*rdsError{
		"list_missing_cluster":  rdsErrorOf(t, list(missingARN)),
		"list_missing_instance": rdsErrorOf(t, list("arn:aws:rds:us-east-1:000000000000:db:test-neptune-tags-missing")),
		"list_not_rds_arn":      rdsErrorOf(t, list("arn:aws:neptune:us-east-1:000000000000:cluster:test-neptune-tags-missing")),
		"list_other_type":       rdsErrorOf(t, list("arn:aws:rds:us-east-1:000000000000:og:test-neptune-tags-missing")),
		"add_missing_cluster":   rdsErrorOf(t, add(missingARN, tags)),
		"add_no_tags":           rdsErrorOf(t, add(missingARN, []types.Tag{})),
		"add_empty_key":         rdsErrorOf(t, add(missingARN, []types.Tag{{Key: aws.String(""), Value: aws.String("kumo")}})),
		"remove_missing":        rdsErrorOf(t, remove(missingARN, []string{"owner"})),
		"remove_no_keys":        rdsErrorOf(t, remove(missingARN, []string{})),
	})
}

func TestNeptune_ErrorCodes(t *testing.T) {
	client := newNeptuneClient(t)
	ctx := t.Context()

	clusterID := "test-neptune-error-codes-cluster"
	instanceID := "test-neptune-error-codes-instance"

	t.Cleanup(func() {
		_, _ = client.DeleteDBInstance(context.Background(), &neptune.DeleteDBInstanceInput{DBInstanceIdentifier: aws.String(instanceID)})
		_, _ = client.DeleteDBCluster(context.Background(), &neptune.DeleteDBClusterInput{DBClusterIdentifier: aws.String(clusterID), SkipFinalSnapshot: aws.Bool(true)})
	})

	createCluster := func() error {
		_, err := client.CreateDBCluster(ctx, &neptune.CreateDBClusterInput{
			DBClusterIdentifier: aws.String(clusterID),
			Engine:              aws.String("neptune"),
		})

		return err
	}
	createInstance := func() error {
		_, err := client.CreateDBInstance(ctx, &neptune.CreateDBInstanceInput{
			DBInstanceIdentifier: aws.String(instanceID),
			DBInstanceClass:      aws.String("db.r5.large"),
			Engine:               aws.String("neptune"),
			DBClusterIdentifier:  aws.String(clusterID),
		})

		return err
	}

	_, missingInstanceErr := client.DescribeDBInstances(ctx, &neptune.DescribeDBInstancesInput{DBInstanceIdentifier: aws.String(instanceID)})

	// The SDK deserializes into the typed fault by wire code, which is what
	// callers such as Terraform match on.
	var notFound *types.DBInstanceNotFoundFault
	if !errors.As(missingInstanceErr, &notFound) {
		t.Errorf("expected *types.DBInstanceNotFoundFault, got %T: %v", missingInstanceErr, missingInstanceErr)
	}

	if err := createCluster(); err != nil {
		t.Fatalf("failed to create cluster: %v", err)
	}

	if err := createInstance(); err != nil {
		t.Fatalf("failed to create instance: %v", err)
	}

	duplicateInstanceErr := createInstance()

	var exists *types.DBInstanceAlreadyExistsFault
	if !errors.As(duplicateInstanceErr, &exists) {
		t.Errorf("expected *types.DBInstanceAlreadyExistsFault, got %T: %v", duplicateInstanceErr, duplicateInstanceErr)
	}

	_, missingClusterErr := client.DescribeDBClusters(ctx, &neptune.DescribeDBClustersInput{DBClusterIdentifier: aws.String("test-neptune-error-codes-missing")})

	golden.New(t).Assert(t.Name(), map[string]*rdsError{
		"instance_missing":   rdsErrorOf(t, missingInstanceErr),
		"instance_duplicate": rdsErrorOf(t, duplicateInstanceErr),
		"cluster_missing":    rdsErrorOf(t, missingClusterErr),
		"cluster_duplicate":  rdsErrorOf(t, createCluster()),
	})
}

func TestNeptune_ClusterNotFound(t *testing.T) {
	client := newNeptuneClient(t)
	ctx := t.Context()

	_, err := client.DeleteDBCluster(ctx, &neptune.DeleteDBClusterInput{
		DBClusterIdentifier: aws.String("non-existent-cluster"),
		SkipFinalSnapshot:   aws.Bool(true),
	})
	if err == nil {
		t.Error("expected error")
	}
}

func TestNeptune_InstanceNotFound(t *testing.T) {
	client := newNeptuneClient(t)
	ctx := t.Context()

	_, err := client.DeleteDBInstance(ctx, &neptune.DeleteDBInstanceInput{
		DBInstanceIdentifier: aws.String("non-existent-instance"),
		SkipFinalSnapshot:    aws.Bool(true),
	})
	if err == nil {
		t.Error("expected error")
	}
}
