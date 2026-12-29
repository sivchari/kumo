//go:build integration

package integration

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/neptune"
	"github.com/aws/aws-sdk-go-v2/service/neptune/types"
	"github.com/aws/aws-sdk-go-v2/service/rds"
	"github.com/aws/smithy-go/middleware"
	"github.com/sivchari/golden"
)

func newNeptuneClient(t *testing.T) *neptune.Client {
	t.Helper()

	return neptune.NewFromConfig(awsConfig(t), func(o *neptune.Options) {
		o.BaseEndpoint = aws.String(testEndpoint())
	})
}

func TestNeptune_DescribeGlobalClusters(t *testing.T) {
	client := newNeptuneClient(t)
	ctx := t.Context()

	out, err := client.DescribeGlobalClusters(ctx, &neptune.DescribeGlobalClustersInput{})
	if err != nil {
		t.Fatalf("failed to describe global clusters: %v", err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name(), out)

	_, missingErr := client.DescribeGlobalClusters(ctx, &neptune.DescribeGlobalClustersInput{GlobalClusterIdentifier: aws.String("test-neptune-global-missing")})

	golden.New(t).Assert(t.Name()+"_missing", rdsErrorOf(t, missingErr))
}

func TestNeptune_ModifyDBCluster(t *testing.T) {
	client := newNeptuneClient(t)
	ctx := t.Context()

	clusterID := "test-neptune-modify-cluster"
	instanceID := "test-neptune-modify-cluster-instance"

	t.Cleanup(func() {
		_, _ = client.DeleteDBInstance(context.Background(), &neptune.DeleteDBInstanceInput{DBInstanceIdentifier: aws.String(instanceID)})
		_, _ = client.ModifyDBCluster(context.Background(), &neptune.ModifyDBClusterInput{
			DBClusterIdentifier: aws.String(clusterID),
			DeletionProtection:  aws.Bool(false),
		})
		_, _ = client.DeleteDBCluster(context.Background(), &neptune.DeleteDBClusterInput{DBClusterIdentifier: aws.String(clusterID), SkipFinalSnapshot: aws.Bool(true)})
	})

	g := golden.New(t, golden.WithIgnoreFields("Endpoint", "ReaderEndpoint", "ClusterCreateTime", "DbClusterResourceId", "ResultMetadata"))

	created, err := client.CreateDBCluster(ctx, &neptune.CreateDBClusterInput{
		DBClusterIdentifier:             aws.String(clusterID),
		Engine:                          aws.String("neptune"),
		AvailabilityZones:               []string{"us-east-1a", "us-east-1b"},
		BackupRetentionPeriod:           aws.Int32(1),
		CopyTagsToSnapshot:              aws.Bool(false),
		DBClusterParameterGroupName:     aws.String("default.neptune1.3"),
		DBSubnetGroupName:               aws.String("default"),
		DeletionProtection:              aws.Bool(false),
		EnableCloudwatchLogsExports:     []string{"audit"},
		EnableIAMDatabaseAuthentication: aws.Bool(false),
		KmsKeyId:                        aws.String("arn:aws:kms:us-east-1:000000000000:key/neptune"),
		PreferredBackupWindow:           aws.String("04:00-05:00"),
		PreferredMaintenanceWindow:      aws.String("mon:06:00-mon:07:00"),
		StorageEncrypted:                aws.Bool(true),
		VpcSecurityGroupIds:             []string{"sg-12345678"},
	})
	if err != nil {
		t.Fatalf("failed to create cluster: %v", err)
	}

	g.Assert(t.Name()+"_create", created)

	if _, err := client.CreateDBInstance(ctx, &neptune.CreateDBInstanceInput{
		DBInstanceIdentifier: aws.String(instanceID),
		DBInstanceClass:      aws.String("db.r5.large"),
		Engine:               aws.String("neptune"),
		DBClusterIdentifier:  aws.String(clusterID),
	}); err != nil {
		t.Fatalf("failed to create instance: %v", err)
	}

	modified, err := client.ModifyDBCluster(ctx, &neptune.ModifyDBClusterInput{
		DBClusterIdentifier:             aws.String(clusterID),
		ApplyImmediately:                aws.Bool(true),
		BackupRetentionPeriod:           aws.Int32(7),
		CopyTagsToSnapshot:              aws.Bool(true),
		DeletionProtection:              aws.Bool(true),
		EnableIAMDatabaseAuthentication: aws.Bool(true),
		EngineVersion:                   aws.String("1.3.2.0"),
		Port:                            aws.Int32(8183),
		PreferredMaintenanceWindow:      aws.String("tue:06:00-tue:07:00"),
		VpcSecurityGroupIds:             []string{},
		CloudwatchLogsExportConfiguration: &types.CloudwatchLogsExportConfiguration{
			EnableLogTypes:  []string{"slowquery"},
			DisableLogTypes: []string{"audit"},
		},
	})
	if err != nil {
		t.Fatalf("failed to modify cluster: %v", err)
	}

	g.Assert(t.Name()+"_modify", modified)

	described, err := client.DescribeDBClusters(ctx, &neptune.DescribeDBClustersInput{DBClusterIdentifier: aws.String(clusterID)})
	if err != nil {
		t.Fatalf("failed to describe cluster: %v", err)
	}

	g.Assert(t.Name()+"_describe", described)

	// The instances of a cluster are upgraded with it.
	instances, err := client.DescribeDBInstances(ctx, &neptune.DescribeDBInstancesInput{DBInstanceIdentifier: aws.String(instanceID)})
	if err != nil {
		t.Fatalf("failed to describe instance: %v", err)
	}

	golden.New(t, golden.WithIgnoreFields("Address", "InstanceCreateTime", "ResultMetadata")).Assert(t.Name()+"_instance", instances)
}

func TestNeptune_DeletionProtection(t *testing.T) {
	client := newNeptuneClient(t)
	ctx := t.Context()

	clusterID := "test-neptune-protected-cluster"
	instanceID := "test-neptune-protected-instance"

	protect := func(ctx context.Context, protected bool) error {
		_, err := client.ModifyDBCluster(ctx, &neptune.ModifyDBClusterInput{
			DBClusterIdentifier: aws.String(clusterID),
			DeletionProtection:  aws.Bool(protected),
		})

		return err
	}
	deleteCluster := func(ctx context.Context) (*neptune.DeleteDBClusterOutput, error) {
		return client.DeleteDBCluster(ctx, &neptune.DeleteDBClusterInput{DBClusterIdentifier: aws.String(clusterID), SkipFinalSnapshot: aws.Bool(true)})
	}

	t.Cleanup(func() {
		_, _ = client.DeleteDBInstance(context.Background(), &neptune.DeleteDBInstanceInput{DBInstanceIdentifier: aws.String(instanceID)})
		_ = protect(context.Background(), false)
		_, _ = deleteCluster(context.Background())
	})

	if _, err := client.CreateDBCluster(ctx, &neptune.CreateDBClusterInput{
		DBClusterIdentifier: aws.String(clusterID),
		Engine:              aws.String("neptune"),
		DeletionProtection:  aws.Bool(true),
	}); err != nil {
		t.Fatalf("failed to create cluster: %v", err)
	}

	if _, err := client.CreateDBInstance(ctx, &neptune.CreateDBInstanceInput{
		DBInstanceIdentifier: aws.String(instanceID),
		DBInstanceClass:      aws.String("db.r5.large"),
		Engine:               aws.String("neptune"),
		DBClusterIdentifier:  aws.String(clusterID),
	}); err != nil {
		t.Fatalf("failed to create instance: %v", err)
	}

	_, clusterErr := deleteCluster(ctx)

	cluster, err := client.DescribeDBClusters(ctx, &neptune.DescribeDBClustersInput{DBClusterIdentifier: aws.String(clusterID)})
	if err != nil {
		t.Fatalf("failed to describe cluster: %v", err)
	}

	// Protection is for the cluster: its instances can still be deleted.
	if _, err := client.DeleteDBInstance(ctx, &neptune.DeleteDBInstanceInput{DBInstanceIdentifier: aws.String(instanceID)}); err != nil {
		t.Fatalf("failed to delete instance: %v", err)
	}

	if err := protect(ctx, false); err != nil {
		t.Fatalf("failed to turn protection off: %v", err)
	}

	deleted, err := deleteCluster(ctx)
	if err != nil {
		t.Fatalf("failed to delete cluster: %v", err)
	}

	golden.New(t).Assert(t.Name(), map[string]any{
		"cluster_error":     rdsErrorOf(t, clusterErr),
		"cluster_protected": cluster.DBClusters[0].DeletionProtection,
		"cluster_status":    cluster.DBClusters[0].Status,
		"deleted_cluster":   deleted.DBCluster.Status,
	})
}

func TestNeptune_DeleteClusterWithInstances(t *testing.T) {
	client := newNeptuneClient(t)
	ctx := t.Context()

	clusterID := "test-neptune-members-cluster"
	instanceIDs := []string{"test-neptune-members-writer", "test-neptune-members-reader"}

	deleteInstance := func(ctx context.Context, id string) error {
		_, err := client.DeleteDBInstance(ctx, &neptune.DeleteDBInstanceInput{DBInstanceIdentifier: aws.String(id)})

		return err
	}
	deleteCluster := func(ctx context.Context) (*neptune.DeleteDBClusterOutput, error) {
		return client.DeleteDBCluster(ctx, &neptune.DeleteDBClusterInput{DBClusterIdentifier: aws.String(clusterID), SkipFinalSnapshot: aws.Bool(true)})
	}

	t.Cleanup(func() {
		for _, id := range instanceIDs {
			_ = deleteInstance(context.Background(), id)
		}

		_, _ = deleteCluster(context.Background())
	})

	if _, err := client.CreateDBCluster(ctx, &neptune.CreateDBClusterInput{
		DBClusterIdentifier: aws.String(clusterID),
		Engine:              aws.String("neptune"),
	}); err != nil {
		t.Fatalf("failed to create cluster: %v", err)
	}

	for _, id := range instanceIDs {
		if _, err := client.CreateDBInstance(ctx, &neptune.CreateDBInstanceInput{
			DBInstanceIdentifier: aws.String(id),
			DBInstanceClass:      aws.String("db.r5.large"),
			Engine:               aws.String("neptune"),
			DBClusterIdentifier:  aws.String(clusterID),
		}); err != nil {
			t.Fatalf("failed to create instance: %v", err)
		}
	}

	refusals := make(map[string]*rdsError, len(instanceIDs))
	members := map[string][]types.DBClusterMember{}

	// The cluster is refused until its last instance is gone. Deleting the
	// writer promotes the reader.
	for _, id := range instanceIDs {
		described, err := client.DescribeDBClusters(ctx, &neptune.DescribeDBClustersInput{DBClusterIdentifier: aws.String(clusterID)})
		if err != nil {
			t.Fatalf("failed to describe cluster: %v", err)
		}

		members["before_deleting_"+id] = described.DBClusters[0].DBClusterMembers

		_, err = deleteCluster(ctx)
		refusals["before_deleting_"+id] = rdsErrorOf(t, err)

		if err := deleteInstance(ctx, id); err != nil {
			t.Fatalf("failed to delete instance: %v", err)
		}
	}

	deleted, err := deleteCluster(ctx)
	if err != nil {
		t.Fatalf("failed to delete cluster: %v", err)
	}

	golden.New(t).Assert(t.Name(), map[string]any{
		"members":         members,
		"refusals":        refusals,
		"deleted_cluster": deleted.DBCluster.Status,
	})
}

func TestNeptune_ModifyDBInstance(t *testing.T) {
	client := newNeptuneClient(t)
	ctx := t.Context()

	clusterID := "test-neptune-modify-instance-cluster"
	instanceID := "test-neptune-modify-instance"

	t.Cleanup(func() {
		_, _ = client.DeleteDBInstance(context.Background(), &neptune.DeleteDBInstanceInput{DBInstanceIdentifier: aws.String(instanceID)})
		_, _ = client.DeleteDBCluster(context.Background(), &neptune.DeleteDBClusterInput{DBClusterIdentifier: aws.String(clusterID), SkipFinalSnapshot: aws.Bool(true)})
	})

	if _, err := client.CreateDBCluster(ctx, &neptune.CreateDBClusterInput{
		DBClusterIdentifier: aws.String(clusterID),
		Engine:              aws.String("neptune"),
	}); err != nil {
		t.Fatalf("failed to create cluster: %v", err)
	}

	g := golden.New(t, golden.WithIgnoreFields("Address", "InstanceCreateTime", "ResultMetadata"))

	created, err := client.CreateDBInstance(ctx, &neptune.CreateDBInstanceInput{
		DBInstanceIdentifier:       aws.String(instanceID),
		DBInstanceClass:            aws.String("db.r5.large"),
		Engine:                     aws.String("neptune"),
		DBClusterIdentifier:        aws.String(clusterID),
		AutoMinorVersionUpgrade:    aws.Bool(true),
		AvailabilityZone:           aws.String("us-east-1a"),
		DBParameterGroupName:       aws.String("default.neptune1.3"),
		DBSubnetGroupName:          aws.String("default"),
		PreferredMaintenanceWindow: aws.String("mon:06:00-mon:07:00"),
		PromotionTier:              aws.Int32(0),
		PubliclyAccessible:         aws.Bool(false),
	})
	if err != nil {
		t.Fatalf("failed to create instance: %v", err)
	}

	g.Assert(t.Name()+"_create", created)

	modified, err := client.ModifyDBInstance(ctx, &neptune.ModifyDBInstanceInput{
		DBInstanceIdentifier:       aws.String(instanceID),
		ApplyImmediately:           aws.Bool(true),
		AutoMinorVersionUpgrade:    aws.Bool(false),
		DBInstanceClass:            aws.String("db.r5.xlarge"),
		PreferredBackupWindow:      aws.String("04:00-05:00"),
		PreferredMaintenanceWindow: aws.String("tue:06:00-tue:07:00"),
		PromotionTier:              aws.Int32(2),
	})
	if err != nil {
		t.Fatalf("failed to modify instance: %v", err)
	}

	g.Assert(t.Name()+"_modify", modified)

	described, err := client.DescribeDBInstances(ctx, &neptune.DescribeDBInstancesInput{DBInstanceIdentifier: aws.String(instanceID)})
	if err != nil {
		t.Fatalf("failed to describe instance: %v", err)
	}

	g.Assert(t.Name()+"_describe", described)
}

func TestNeptune_ModifyErrors(t *testing.T) {
	client := newNeptuneClient(t)
	ctx := t.Context()

	_, clusterErr := client.ModifyDBCluster(ctx, &neptune.ModifyDBClusterInput{DBClusterIdentifier: aws.String("test-neptune-modify-missing")})
	_, instanceErr := client.ModifyDBInstance(ctx, &neptune.ModifyDBInstanceInput{DBInstanceIdentifier: aws.String("test-neptune-modify-missing")})

	golden.New(t).Assert(t.Name(), map[string]*rdsError{
		"cluster_missing":  rdsErrorOf(t, clusterErr),
		"instance_missing": rdsErrorOf(t, instanceErr),
	})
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

	// The ARN of another region does not name the cluster here.
	elsewhere := strings.Replace(resources["cluster"], ":us-east-1:", ":eu-west-1:", 1)
	_, err = client.ListTagsForResource(ctx, &neptune.ListTagsForResourceInput{ResourceName: aws.String(elsewhere)})
	if code := clusterGroupErrorCode(err); code != "DBClusterNotFoundFault" {
		t.Errorf("tags of %s: code %q, want DBClusterNotFoundFault", elsewhere, code)
	}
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
	_, deleteClusterErr := client.DeleteDBCluster(ctx, &neptune.DeleteDBClusterInput{
		DBClusterIdentifier: aws.String("test-neptune-error-codes-missing"),
		SkipFinalSnapshot:   aws.Bool(true),
	})
	_, deleteInstanceErr := client.DeleteDBInstance(ctx, &neptune.DeleteDBInstanceInput{
		DBInstanceIdentifier: aws.String("test-neptune-error-codes-missing"),
	})

	golden.New(t).Assert(t.Name(), map[string]*rdsError{
		"instance_missing":        rdsErrorOf(t, missingInstanceErr),
		"instance_duplicate":      rdsErrorOf(t, duplicateInstanceErr),
		"cluster_missing":         rdsErrorOf(t, missingClusterErr),
		"cluster_duplicate":       rdsErrorOf(t, createCluster()),
		"delete_missing_cluster":  rdsErrorOf(t, deleteClusterErr),
		"delete_missing_instance": rdsErrorOf(t, deleteInstanceErr),
	})
}

func TestNeptune_DescribeDBClustersFilter(t *testing.T) {
	client := newNeptuneClient(t)
	const clusterID = "test-neptune-filter-cluster"

	createNeptuneClusterForDelete(t, client, clusterID)

	for value, want := range map[string]int{clusterID: 1, "test-neptune-filter-unknown": 0} {
		out, err := client.DescribeDBClusters(t.Context(), &neptune.DescribeDBClustersInput{
			Filters: []types.Filter{{Name: aws.String("db-cluster-id"), Values: []string{value}}},
		})
		if err != nil {
			t.Fatalf("failed to describe clusters: %v", err)
		}

		if len(out.DBClusters) != want {
			t.Errorf("clusters filtered by %s = %d, want %d", value, len(out.DBClusters), want)
		}
	}
}

// Identifiers are stored in lowercase and name the same resource in any case.
func TestNeptune_IdentifiersIgnoreCase(t *testing.T) {
	client := newNeptuneClient(t)
	ctx := t.Context()

	clusterID, instanceID := "test-neptune-case-cluster", "test-neptune-case-instance"

	// The subnet group is of RDS, which shares its groups with Neptune.
	_, subnetIDs := createRDSTestNetwork(t, "10.97.0.0/16", "us-east-1a", "us-east-1b")
	rdsClient, groupName := newRDSClient(t), "test-neptune-case-group"
	deleteRDSSubnetGroupOnCleanup(t, rdsClient, groupName)

	if _, err := rdsClient.CreateDBSubnetGroup(ctx, &rds.CreateDBSubnetGroupInput{
		DBSubnetGroupName:        aws.String(groupName),
		DBSubnetGroupDescription: aws.String("case"),
		SubnetIds:                subnetIDs,
	}); err != nil {
		t.Fatalf("failed to create the subnet group: %v", err)
	}

	// Cleanups run last first, so the group outlives what names it.
	t.Cleanup(func() {
		_, _ = client.DeleteDBInstance(context.Background(), &neptune.DeleteDBInstanceInput{DBInstanceIdentifier: aws.String(instanceID)})
		_, _ = client.DeleteDBCluster(context.Background(), &neptune.DeleteDBClusterInput{DBClusterIdentifier: aws.String(clusterID), SkipFinalSnapshot: aws.Bool(true)})
	})

	cluster, err := client.CreateDBCluster(ctx, &neptune.CreateDBClusterInput{
		DBClusterIdentifier: aws.String("Test-Neptune-Case-Cluster"),
		Engine:              aws.String("neptune"),
		DBSubnetGroupName:   aws.String("Test-Neptune-Case-Group"),
	})
	if err != nil {
		t.Fatalf("failed to create cluster: %v", err)
	}

	instance, err := client.CreateDBInstance(ctx, &neptune.CreateDBInstanceInput{
		DBInstanceIdentifier: aws.String("Test-Neptune-Case-Instance"),
		DBInstanceClass:      aws.String("db.r5.large"),
		Engine:               aws.String("neptune"),
		DBClusterIdentifier:  aws.String("TEST-NEPTUNE-CASE-CLUSTER"),
		DBSubnetGroupName:    aws.String("TEST-NEPTUNE-CASE-GROUP"),
	})
	if err != nil {
		t.Fatalf("failed to create instance: %v", err)
	}

	_, duplicateErr := client.CreateDBCluster(ctx, &neptune.CreateDBClusterInput{
		DBClusterIdentifier: aws.String("TEST-neptune-case-cluster"),
		Engine:              aws.String("neptune"),
	})

	described, err := client.DescribeDBInstances(ctx, &neptune.DescribeDBInstancesInput{DBInstanceIdentifier: aws.String("TEST-NEPTUNE-CASE-INSTANCE")})
	if err != nil {
		t.Fatalf("failed to describe instance: %v", err)
	}

	tags, err := client.ListTagsForResource(ctx, &neptune.ListTagsForResourceInput{
		ResourceName: aws.String("arn:aws:rds:us-east-1:000000000000:db:Test-Neptune-Case-Instance"),
	})
	if err != nil {
		t.Fatalf("failed to list tags: %v", err)
	}

	// A create refuses what a rename does.
	_, invalidClusterErr := client.CreateDBCluster(ctx, &neptune.CreateDBClusterInput{
		DBClusterIdentifier: aws.String("ends-with-"),
		Engine:              aws.String("neptune"),
	})
	_, invalidInstanceErr := client.CreateDBInstance(ctx, &neptune.CreateDBInstanceInput{
		DBInstanceIdentifier: aws.String("two--hyphens"),
		DBInstanceClass:      aws.String("db.r5.large"),
		Engine:               aws.String("neptune"),
		DBClusterIdentifier:  aws.String(clusterID),
	})

	golden.New(t).Assert(t.Name(), map[string]any{
		"cluster":          cluster.DBCluster.DBClusterIdentifier,
		"instance":         instance.DBInstance.DBInstanceIdentifier,
		"instance_cluster": instance.DBInstance.DBClusterIdentifier,
		"described":        described.DBInstances[0].DBInstanceIdentifier,
		"tags":             len(tags.TagList),
		"duplicate":        rdsErrorOf(t, duplicateErr),
		"cluster_group":    cluster.DBCluster.DBSubnetGroup,
		"instance_group":   instance.DBInstance.DBSubnetGroup,
		"invalid_cluster":  rdsErrorOf(t, invalidClusterErr),
		"invalid_instance": rdsErrorOf(t, invalidInstanceErr),
	})
}

func TestNeptune_Rename(t *testing.T) {
	client := newNeptuneClient(t)
	ctx := t.Context()

	clusterID, renamedClusterID := "test-neptune-rename-cluster", "test-neptune-renamed-cluster"
	instanceID, renamedInstanceID := "test-neptune-rename-instance", "test-neptune-renamed-instance"
	otherClusterID, otherInstanceID := "test-neptune-rename-other-cluster", "test-neptune-rename-other-instance"

	t.Cleanup(func() {
		for _, id := range []string{instanceID, renamedInstanceID, otherInstanceID} {
			_, _ = client.DeleteDBInstance(context.Background(), &neptune.DeleteDBInstanceInput{DBInstanceIdentifier: aws.String(id)})
		}

		for _, id := range []string{clusterID, renamedClusterID, otherClusterID} {
			_, _ = client.DeleteDBCluster(context.Background(), &neptune.DeleteDBClusterInput{DBClusterIdentifier: aws.String(id), SkipFinalSnapshot: aws.Bool(true)})
		}
	})

	for cluster, instance := range map[string]string{clusterID: instanceID, otherClusterID: otherInstanceID} {
		if _, err := client.CreateDBCluster(ctx, &neptune.CreateDBClusterInput{
			DBClusterIdentifier: aws.String(cluster),
			Engine:              aws.String("neptune"),
			Tags:                []types.Tag{{Key: aws.String("env"), Value: aws.String("test")}},
		}); err != nil {
			t.Fatalf("failed to create cluster: %v", err)
		}

		if _, err := client.CreateDBInstance(ctx, &neptune.CreateDBInstanceInput{
			DBInstanceIdentifier: aws.String(instance),
			DBInstanceClass:      aws.String("db.r5.large"),
			Engine:               aws.String("neptune"),
			DBClusterIdentifier:  aws.String(cluster),
		}); err != nil {
			t.Fatalf("failed to create instance: %v", err)
		}
	}

	modifyCluster := func(id, newID string) error {
		_, err := client.ModifyDBCluster(ctx, &neptune.ModifyDBClusterInput{
			DBClusterIdentifier:    aws.String(id),
			NewDBClusterIdentifier: aws.String(newID),
			ApplyImmediately:       aws.Bool(true),
		})

		return err
	}
	modifyInstance := func(id, newID string) error {
		_, err := client.ModifyDBInstance(ctx, &neptune.ModifyDBInstanceInput{
			DBInstanceIdentifier:    aws.String(id),
			NewDBInstanceIdentifier: aws.String(newID),
			ApplyImmediately:        aws.Bool(true),
		})

		return err
	}

	takenClusterErr := modifyCluster(clusterID, otherClusterID)
	takenInstanceErr := modifyInstance(instanceID, otherInstanceID)
	invalidClusterErr := modifyCluster(clusterID, "ends-with-")
	invalidInstanceErr := modifyInstance(instanceID, "two--hyphens")

	if err := modifyCluster(clusterID, renamedClusterID); err != nil {
		t.Fatalf("failed to rename cluster: %v", err)
	}

	if err := modifyInstance(instanceID, renamedInstanceID); err != nil {
		t.Fatalf("failed to rename instance: %v", err)
	}

	cluster, err := client.DescribeDBClusters(ctx, &neptune.DescribeDBClustersInput{DBClusterIdentifier: aws.String(renamedClusterID)})
	if err != nil {
		t.Fatalf("failed to describe cluster: %v", err)
	}

	instance, err := client.DescribeDBInstances(ctx, &neptune.DescribeDBInstancesInput{DBInstanceIdentifier: aws.String(renamedInstanceID)})
	if err != nil {
		t.Fatalf("failed to describe instance: %v", err)
	}

	tags, err := client.ListTagsForResource(ctx, &neptune.ListTagsForResourceInput{ResourceName: cluster.DBClusters[0].DBClusterArn})
	if err != nil {
		t.Fatalf("failed to list tags: %v", err)
	}

	_, oldClusterErr := client.DescribeDBClusters(ctx, &neptune.DescribeDBClustersInput{DBClusterIdentifier: aws.String(clusterID)})
	_, oldInstanceErr := client.DescribeDBInstances(ctx, &neptune.DescribeDBInstancesInput{DBInstanceIdentifier: aws.String(instanceID)})

	firstLabel := func(host *string) string {
		label, _, _ := strings.Cut(aws.ToString(host), ".")

		return label
	}

	golden.New(t, golden.WithIgnoreFields("Endpoint", "ReaderEndpoint", "ClusterCreateTime", "DbClusterResourceId", "InstanceCreateTime", "ResultMetadata")).
		Assert(t.Name(), map[string]any{
			"cluster":          cluster.DBClusters[0],
			"instance":         instance.DBInstances[0],
			"tags":             tags.TagList,
			"cluster_host":     firstLabel(cluster.DBClusters[0].Endpoint),
			"reader_host":      firstLabel(cluster.DBClusters[0].ReaderEndpoint),
			"instance_host":    firstLabel(instance.DBInstances[0].Endpoint.Address),
			"taken_cluster":    rdsErrorOf(t, takenClusterErr),
			"taken_instance":   rdsErrorOf(t, takenInstanceErr),
			"invalid_cluster":  rdsErrorOf(t, invalidClusterErr),
			"invalid_instance": rdsErrorOf(t, invalidInstanceErr),
			"old_cluster":      rdsErrorOf(t, oldClusterErr),
			"old_instance":     rdsErrorOf(t, oldInstanceErr),
		})
}

func TestNeptune_ClusterPort(t *testing.T) {
	client := newNeptuneClient(t)
	ctx := t.Context()

	clusterID := "test-neptune-port-cluster"
	instanceID := "test-neptune-port-instance"

	t.Cleanup(func() {
		_, _ = client.DeleteDBInstance(context.Background(), &neptune.DeleteDBInstanceInput{DBInstanceIdentifier: aws.String(instanceID)})
		_, _ = client.DeleteDBCluster(context.Background(), &neptune.DeleteDBClusterInput{DBClusterIdentifier: aws.String(clusterID), SkipFinalSnapshot: aws.Bool(true)})
	})

	if _, err := client.CreateDBCluster(ctx, &neptune.CreateDBClusterInput{
		DBClusterIdentifier: aws.String(clusterID),
		Engine:              aws.String("neptune"),
		Port:                aws.Int32(9000),
	}); err != nil {
		t.Fatalf("failed to create cluster: %v", err)
	}

	created, err := client.CreateDBInstance(ctx, &neptune.CreateDBInstanceInput{
		DBInstanceIdentifier: aws.String(instanceID),
		DBInstanceClass:      aws.String("db.r5.large"),
		Engine:               aws.String("neptune"),
		DBClusterIdentifier:  aws.String(clusterID),
	})
	if err != nil {
		t.Fatalf("failed to create instance: %v", err)
	}

	if _, err := client.ModifyDBCluster(ctx, &neptune.ModifyDBClusterInput{
		DBClusterIdentifier: aws.String(clusterID),
		Port:                aws.Int32(9001),
	}); err != nil {
		t.Fatalf("failed to modify cluster: %v", err)
	}

	described, err := client.DescribeDBInstances(ctx, &neptune.DescribeDBInstancesInput{DBInstanceIdentifier: aws.String(instanceID)})
	if err != nil {
		t.Fatalf("failed to describe instance: %v", err)
	}

	golden.New(t).Assert(t.Name(), map[string]*int32{
		"created":  created.DBInstance.Endpoint.Port,
		"modified": described.DBInstances[0].Endpoint.Port,
	})
}

func TestNeptune_EmptyNames(t *testing.T) {
	client := newNeptuneClient(t)
	ctx := t.Context()

	clusterID := "test-neptune-empty-names-cluster"
	instanceID := "test-neptune-empty-names-instance"

	t.Cleanup(func() {
		_, _ = client.DeleteDBInstance(context.Background(), &neptune.DeleteDBInstanceInput{DBInstanceIdentifier: aws.String(instanceID)})
		_, _ = client.DeleteDBCluster(context.Background(), &neptune.DeleteDBClusterInput{DBClusterIdentifier: aws.String(clusterID), SkipFinalSnapshot: aws.Bool(true)})
	})

	cluster, err := client.CreateDBCluster(ctx, &neptune.CreateDBClusterInput{
		DBClusterIdentifier:         aws.String(clusterID),
		Engine:                      aws.String("neptune"),
		DBClusterParameterGroupName: aws.String(""),
		DBSubnetGroupName:           aws.String(""),
		VpcSecurityGroupIds:         []string{""},
	})
	if err != nil {
		t.Fatalf("failed to create cluster: %v", err)
	}

	instance, err := client.CreateDBInstance(ctx, &neptune.CreateDBInstanceInput{
		DBInstanceIdentifier: aws.String(instanceID),
		DBInstanceClass:      aws.String("db.r5.large"),
		Engine:               aws.String("neptune"),
		DBClusterIdentifier:  aws.String(clusterID),
		DBParameterGroupName: aws.String(""),
		DBSubnetGroupName:    aws.String(""),
	})
	if err != nil {
		t.Fatalf("failed to create instance: %v", err)
	}

	golden.New(t, golden.WithIgnoreFields("Endpoint", "ReaderEndpoint", "ClusterCreateTime", "DbClusterResourceId", "InstanceCreateTime", "ResultMetadata")).
		Assert(t.Name(), map[string]any{"cluster": cluster.DBCluster, "instance": instance.DBInstance})
}

func TestNeptune_MissingParameter(t *testing.T) {
	client := newNeptuneClient(t)
	ctx := t.Context()

	// The SDK rejects missing required parameters before sending, so drop its
	// validation to exercise the server.
	skipValidation := func(o *neptune.Options) {
		o.APIOptions = append(o.APIOptions, func(stack *middleware.Stack) error {
			_, err := stack.Initialize.Remove("OperationInputValidation")

			return err
		})
	}

	_, createClusterErr := client.CreateDBCluster(ctx, &neptune.CreateDBClusterInput{Engine: aws.String("neptune")}, skipValidation)
	_, deleteClusterErr := client.DeleteDBCluster(ctx, &neptune.DeleteDBClusterInput{}, skipValidation)
	_, modifyClusterErr := client.ModifyDBCluster(ctx, &neptune.ModifyDBClusterInput{}, skipValidation)
	_, createInstanceErr := client.CreateDBInstance(ctx, &neptune.CreateDBInstanceInput{Engine: aws.String("neptune")}, skipValidation)
	_, deleteInstanceErr := client.DeleteDBInstance(ctx, &neptune.DeleteDBInstanceInput{}, skipValidation)
	_, modifyInstanceErr := client.ModifyDBInstance(ctx, &neptune.ModifyDBInstanceInput{}, skipValidation)
	_, classErr := client.CreateDBInstance(ctx, &neptune.CreateDBInstanceInput{
		DBInstanceIdentifier: aws.String("test-neptune-missing-class-instance"),
		Engine:               aws.String("neptune"),
	}, skipValidation)

	golden.New(t).Assert(t.Name(), map[string]*rdsError{
		"create_cluster":  rdsErrorOf(t, createClusterErr),
		"delete_cluster":  rdsErrorOf(t, deleteClusterErr),
		"modify_cluster":  rdsErrorOf(t, modifyClusterErr),
		"create_instance": rdsErrorOf(t, createInstanceErr),
		"delete_instance": rdsErrorOf(t, deleteInstanceErr),
		"modify_instance": rdsErrorOf(t, modifyInstanceErr),
		"instance_class":  rdsErrorOf(t, classErr),
	})
}

func TestNeptune_SettingRangeErrors(t *testing.T) {
	client := newNeptuneClient(t)
	ctx := t.Context()

	clusterID := "test-neptune-range-cluster"
	instanceID := "test-neptune-range-instance"

	t.Cleanup(func() {
		_, _ = client.DeleteDBInstance(context.Background(), &neptune.DeleteDBInstanceInput{DBInstanceIdentifier: aws.String(instanceID)})
		_, _ = client.DeleteDBCluster(context.Background(), &neptune.DeleteDBClusterInput{DBClusterIdentifier: aws.String(clusterID), SkipFinalSnapshot: aws.Bool(true)})
	})

	createCluster := &neptune.CreateDBClusterInput{
		DBClusterIdentifier: aws.String(clusterID),
		Engine:              aws.String("neptune"),
		Port:                aws.Int32(80),
	}
	_, createPortErr := client.CreateDBCluster(ctx, createCluster)

	createCluster.Port, createCluster.BackupRetentionPeriod = nil, aws.Int32(0)
	_, createRetentionErr := client.CreateDBCluster(ctx, createCluster)

	createCluster.BackupRetentionPeriod = nil
	if _, err := client.CreateDBCluster(ctx, createCluster); err != nil {
		t.Fatalf("failed to create cluster: %v", err)
	}

	createInstance := &neptune.CreateDBInstanceInput{
		DBInstanceIdentifier: aws.String(instanceID),
		DBInstanceClass:      aws.String("db.r5.large"),
		Engine:               aws.String("neptune"),
		DBClusterIdentifier:  aws.String(clusterID),
		PromotionTier:        aws.Int32(16),
	}
	_, createTierErr := client.CreateDBInstance(ctx, createInstance)

	createInstance.PromotionTier = nil
	if _, err := client.CreateDBInstance(ctx, createInstance); err != nil {
		t.Fatalf("failed to create instance: %v", err)
	}

	_, modifyPortErr := client.ModifyDBCluster(ctx, &neptune.ModifyDBClusterInput{
		DBClusterIdentifier: aws.String(clusterID),
		Port:                aws.Int32(65536),
	})
	_, modifyRetentionErr := client.ModifyDBCluster(ctx, &neptune.ModifyDBClusterInput{
		DBClusterIdentifier:   aws.String(clusterID),
		BackupRetentionPeriod: aws.Int32(36),
	})
	_, modifyTierErr := client.ModifyDBInstance(ctx, &neptune.ModifyDBInstanceInput{
		DBInstanceIdentifier: aws.String(instanceID),
		PromotionTier:        aws.Int32(-1),
	})

	golden.New(t).Assert(t.Name(), map[string]*rdsError{
		"create_port":      rdsErrorOf(t, createPortErr),
		"create_retention": rdsErrorOf(t, createRetentionErr),
		"create_tier":      rdsErrorOf(t, createTierErr),
		"modify_port":      rdsErrorOf(t, modifyPortErr),
		"modify_retention": rdsErrorOf(t, modifyRetentionErr),
		"modify_tier":      rdsErrorOf(t, modifyTierErr),
	})
}

func TestNeptune_CreateDBInstanceWithoutCluster(t *testing.T) {
	client := newNeptuneClient(t)
	instanceID := "test-neptune-no-cluster-instance"

	create := func(clusterID string) error {
		_, err := client.CreateDBInstance(t.Context(), &neptune.CreateDBInstanceInput{
			DBInstanceIdentifier: aws.String(instanceID),
			DBInstanceClass:      aws.String("db.r5.large"),
			Engine:               aws.String("neptune"),
			DBClusterIdentifier:  aws.String(clusterID),
		})

		return err
	}

	golden.New(t).Assert(t.Name(), map[string]*rdsError{
		"none":    rdsErrorOf(t, create("")),
		"unknown": rdsErrorOf(t, create("test-neptune-unknown-cluster")),
	})
}
