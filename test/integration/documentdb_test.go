//go:build integration

package integration

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	awshttp "github.com/aws/aws-sdk-go-v2/aws/transport/http"
	"github.com/aws/aws-sdk-go-v2/service/docdb"
	"github.com/aws/aws-sdk-go-v2/service/docdb/types"
	"github.com/aws/smithy-go"
	"github.com/aws/smithy-go/middleware"
	"github.com/sivchari/golden"
)

func newDocDBClient(t *testing.T) *docdb.Client {
	t.Helper()

	return docdb.NewFromConfig(awsConfig(t), func(o *docdb.Options) {
		o.BaseEndpoint = aws.String(testEndpoint())
	})
}

func TestDocDB_CreateAndDeleteCluster(t *testing.T) {
	t.Parallel()

	client := newDocDBClient(t)
	ctx := t.Context()

	clusterID := "test-docdb-cluster"

	createResult, err := client.CreateDBCluster(ctx, &docdb.CreateDBClusterInput{
		DBClusterIdentifier: aws.String(clusterID),
		Engine:              aws.String("docdb"),
		MasterUsername:      aws.String("admin"),
		MasterUserPassword:  aws.String("password123"),
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteDBCluster(context.Background(), &docdb.DeleteDBClusterInput{
			DBClusterIdentifier: aws.String(clusterID),
			SkipFinalSnapshot:   aws.Bool(true),
		})
	})

	g := golden.New(t, golden.WithIgnoreFields("DBClusterArn", "DbClusterResourceId", "ClusterCreateTime", "Endpoint", "ReaderEndpoint", "AllocatedStorage", "AvailabilityZones", "BackupRetentionPeriod", "Port", "ResultMetadata"))
	g.Assert(t.Name()+"_create", createResult)

	// Describe cluster.
	descResult, err := client.DescribeDBClusters(ctx, &docdb.DescribeDBClustersInput{
		DBClusterIdentifier: aws.String(clusterID),
	})
	if err != nil {
		t.Fatal(err)
	}
	g.Assert(t.Name()+"_describe", descResult)

	// Delete cluster.
	_, err = client.DeleteDBCluster(ctx, &docdb.DeleteDBClusterInput{
		DBClusterIdentifier: aws.String(clusterID),
		SkipFinalSnapshot:   aws.Bool(true),
	})
	if err != nil {
		t.Fatal(err)
	}

	// Verify cluster is deleted.
	_, err = client.DescribeDBClusters(ctx, &docdb.DescribeDBClustersInput{
		DBClusterIdentifier: aws.String(clusterID),
	})
	if err == nil {
		t.Error("expected error after delete")
	}
}

func TestDocDB_CreateAndDeleteInstance(t *testing.T) {
	t.Parallel()

	client := newDocDBClient(t)
	ctx := t.Context()

	clusterID := "test-docdb-cluster-for-instance"
	instanceID := "test-docdb-instance"

	// Create cluster first.
	_, err := client.CreateDBCluster(ctx, &docdb.CreateDBClusterInput{
		DBClusterIdentifier: aws.String(clusterID),
		Engine:              aws.String("docdb"),
		MasterUsername:      aws.String("admin"),
		MasterUserPassword:  aws.String("password123"),
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteDBInstance(context.Background(), &docdb.DeleteDBInstanceInput{
			DBInstanceIdentifier: aws.String(instanceID),
		})
		_, _ = client.DeleteDBCluster(context.Background(), &docdb.DeleteDBClusterInput{
			DBClusterIdentifier: aws.String(clusterID),
			SkipFinalSnapshot:   aws.Bool(true),
		})
	})

	// Create instance in cluster.
	createResult, err := client.CreateDBInstance(ctx, &docdb.CreateDBInstanceInput{
		DBInstanceIdentifier: aws.String(instanceID),
		DBInstanceClass:      aws.String("db.r5.large"),
		Engine:               aws.String("docdb"),
		DBClusterIdentifier:  aws.String(clusterID),
	})
	if err != nil {
		t.Fatal(err)
	}

	g := golden.New(t, golden.WithIgnoreFields("DBInstanceArn", "DbiResourceId", "InstanceCreateTime", "Address", "AllocatedStorage", "BackupRetentionPeriod", "AvailabilityZone", "Port", "ResultMetadata"))
	g.Assert(t.Name()+"_create", createResult)

	// Describe instance.
	descResult, err := client.DescribeDBInstances(ctx, &docdb.DescribeDBInstancesInput{
		DBInstanceIdentifier: aws.String(instanceID),
	})
	if err != nil {
		t.Fatal(err)
	}
	g.Assert(t.Name()+"_describe", descResult)
}

func TestDocDB_DescribeClusters(t *testing.T) {
	t.Parallel()

	client := newDocDBClient(t)
	ctx := t.Context()

	clusterID := "test-docdb-describe-cluster"

	_, err := client.CreateDBCluster(ctx, &docdb.CreateDBClusterInput{
		DBClusterIdentifier: aws.String(clusterID),
		Engine:              aws.String("docdb"),
		MasterUsername:      aws.String("admin"),
		MasterUserPassword:  aws.String("password123"),
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteDBCluster(context.Background(), &docdb.DeleteDBClusterInput{
			DBClusterIdentifier: aws.String(clusterID),
			SkipFinalSnapshot:   aws.Bool(true),
		})
	})

	descResult, err := client.DescribeDBClusters(ctx, &docdb.DescribeDBClustersInput{
		DBClusterIdentifier: aws.String(clusterID),
	})
	if err != nil {
		t.Fatal(err)
	}

	g := golden.New(t, golden.WithIgnoreFields("DBClusterArn", "DbClusterResourceId", "ClusterCreateTime", "Endpoint", "ReaderEndpoint", "Port", "ResultMetadata"))
	g.Assert(t.Name(), descResult)
}

func TestDocDB_ModifyCluster(t *testing.T) {
	t.Parallel()

	client := newDocDBClient(t)
	ctx := t.Context()

	clusterID := "test-docdb-modify-cluster"

	_, err := client.CreateDBCluster(ctx, &docdb.CreateDBClusterInput{
		DBClusterIdentifier: aws.String(clusterID),
		Engine:              aws.String("docdb"),
		MasterUsername:      aws.String("admin"),
		MasterUserPassword:  aws.String("password123"),
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.ModifyDBCluster(context.Background(), &docdb.ModifyDBClusterInput{
			DBClusterIdentifier: aws.String(clusterID),
			DeletionProtection:  aws.Bool(false),
		})
		_, _ = client.DeleteDBCluster(context.Background(), &docdb.DeleteDBClusterInput{
			DBClusterIdentifier: aws.String(clusterID),
			SkipFinalSnapshot:   aws.Bool(true),
		})
	})

	modifyResult, err := client.ModifyDBCluster(ctx, &docdb.ModifyDBClusterInput{
		DBClusterIdentifier: aws.String(clusterID),
		DeletionProtection:  aws.Bool(true),
	})
	if err != nil {
		t.Fatal(err)
	}

	g := golden.New(t, golden.WithIgnoreFields("DBClusterArn", "DbClusterResourceId", "ClusterCreateTime", "Endpoint", "ReaderEndpoint", "Port", "ResultMetadata"))
	g.Assert(t.Name(), modifyResult)
}

func TestDocDB_DeletionProtection(t *testing.T) {
	t.Parallel()

	client := newDocDBClient(t)
	ctx := t.Context()

	clusterID := "test-docdb-protected-cluster"
	instanceID := "test-docdb-protected-instance"

	protect := func(ctx context.Context, protected bool) error {
		_, err := client.ModifyDBCluster(ctx, &docdb.ModifyDBClusterInput{
			DBClusterIdentifier: aws.String(clusterID),
			DeletionProtection:  aws.Bool(protected),
		})

		return err
	}
	deleteCluster := func(ctx context.Context) (*docdb.DeleteDBClusterOutput, error) {
		return client.DeleteDBCluster(ctx, &docdb.DeleteDBClusterInput{DBClusterIdentifier: aws.String(clusterID), SkipFinalSnapshot: aws.Bool(true)})
	}

	t.Cleanup(func() {
		_, _ = client.DeleteDBInstance(context.Background(), &docdb.DeleteDBInstanceInput{DBInstanceIdentifier: aws.String(instanceID)})
		_ = protect(context.Background(), false)
		_, _ = deleteCluster(context.Background())
	})

	if _, err := client.CreateDBCluster(ctx, &docdb.CreateDBClusterInput{
		DBClusterIdentifier: aws.String(clusterID),
		Engine:              aws.String("docdb"),
		DeletionProtection:  aws.Bool(true),
	}); err != nil {
		t.Fatalf("failed to create cluster: %v", err)
	}

	if _, err := client.CreateDBInstance(ctx, &docdb.CreateDBInstanceInput{
		DBInstanceIdentifier: aws.String(instanceID),
		DBInstanceClass:      aws.String("db.r5.large"),
		Engine:               aws.String("docdb"),
		DBClusterIdentifier:  aws.String(clusterID),
	}); err != nil {
		t.Fatalf("failed to create instance: %v", err)
	}

	_, clusterErr := deleteCluster(ctx)

	cluster, err := client.DescribeDBClusters(ctx, &docdb.DescribeDBClustersInput{DBClusterIdentifier: aws.String(clusterID)})
	if err != nil {
		t.Fatalf("failed to describe cluster: %v", err)
	}

	// Protection is for the cluster: its instances can still be deleted.
	if _, err := client.DeleteDBInstance(ctx, &docdb.DeleteDBInstanceInput{DBInstanceIdentifier: aws.String(instanceID)}); err != nil {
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

func TestDocDB_DeleteClusterWithInstances(t *testing.T) {
	t.Parallel()

	client := newDocDBClient(t)
	ctx := t.Context()

	clusterID := "test-docdb-members-cluster"
	instanceIDs := []string{"test-docdb-members-writer", "test-docdb-members-reader"}

	deleteInstance := func(ctx context.Context, id string) error {
		_, err := client.DeleteDBInstance(ctx, &docdb.DeleteDBInstanceInput{DBInstanceIdentifier: aws.String(id)})

		return err
	}
	deleteCluster := func(ctx context.Context) (*docdb.DeleteDBClusterOutput, error) {
		return client.DeleteDBCluster(ctx, &docdb.DeleteDBClusterInput{DBClusterIdentifier: aws.String(clusterID), SkipFinalSnapshot: aws.Bool(true)})
	}

	t.Cleanup(func() {
		for _, id := range instanceIDs {
			_ = deleteInstance(context.Background(), id)
		}

		_, _ = deleteCluster(context.Background())
	})

	if _, err := client.CreateDBCluster(ctx, &docdb.CreateDBClusterInput{
		DBClusterIdentifier: aws.String(clusterID),
		Engine:              aws.String("docdb"),
	}); err != nil {
		t.Fatalf("failed to create cluster: %v", err)
	}

	for _, id := range instanceIDs {
		if _, err := client.CreateDBInstance(ctx, &docdb.CreateDBInstanceInput{
			DBInstanceIdentifier: aws.String(id),
			DBInstanceClass:      aws.String("db.r5.large"),
			Engine:               aws.String("docdb"),
			DBClusterIdentifier:  aws.String(clusterID),
		}); err != nil {
			t.Fatalf("failed to create instance: %v", err)
		}
	}

	refusals := make(map[string]*rdsError, len(instanceIDs))

	// The cluster is refused until its last instance is gone.
	for _, id := range instanceIDs {
		_, err := deleteCluster(ctx)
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
		"refusals":        refusals,
		"deleted_cluster": deleted.DBCluster.Status,
	})
}

func TestDocDB_DescribeInstances(t *testing.T) {
	t.Parallel()

	client := newDocDBClient(t)
	ctx := t.Context()

	clusterID := "test-docdb-cluster-for-desc-inst"
	instanceID := "test-docdb-desc-instance"

	// Create cluster first.
	_, err := client.CreateDBCluster(ctx, &docdb.CreateDBClusterInput{
		DBClusterIdentifier: aws.String(clusterID),
		Engine:              aws.String("docdb"),
		MasterUsername:      aws.String("admin"),
		MasterUserPassword:  aws.String("password123"),
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteDBInstance(context.Background(), &docdb.DeleteDBInstanceInput{
			DBInstanceIdentifier: aws.String(instanceID),
		})
		_, _ = client.DeleteDBCluster(context.Background(), &docdb.DeleteDBClusterInput{
			DBClusterIdentifier: aws.String(clusterID),
			SkipFinalSnapshot:   aws.Bool(true),
		})
	})

	_, err = client.CreateDBInstance(ctx, &docdb.CreateDBInstanceInput{
		DBInstanceIdentifier: aws.String(instanceID),
		DBInstanceClass:      aws.String("db.r5.large"),
		Engine:               aws.String("docdb"),
		DBClusterIdentifier:  aws.String(clusterID),
	})
	if err != nil {
		t.Fatal(err)
	}

	descResult, err := client.DescribeDBInstances(ctx, &docdb.DescribeDBInstancesInput{
		DBInstanceIdentifier: aws.String(instanceID),
	})
	if err != nil {
		t.Fatal(err)
	}

	g := golden.New(t, golden.WithIgnoreFields("DBInstanceArn", "DbiResourceId", "InstanceCreateTime", "Address", "Port", "ResultMetadata"))
	g.Assert(t.Name(), descResult)
}

func TestDocDB_ClusterNotFound(t *testing.T) {
	t.Parallel()

	client := newDocDBClient(t)
	ctx := t.Context()

	_, err := client.DeleteDBCluster(ctx, &docdb.DeleteDBClusterInput{
		DBClusterIdentifier: aws.String("non-existent-cluster"),
		SkipFinalSnapshot:   aws.Bool(true),
	})
	if err == nil {
		t.Error("expected error")
	}
}

func TestDocDB_DuplicateCluster(t *testing.T) {
	t.Parallel()

	client := newDocDBClient(t)
	ctx := t.Context()

	clusterID := "test-docdb-duplicate-cluster"

	_, err := client.CreateDBCluster(ctx, &docdb.CreateDBClusterInput{
		DBClusterIdentifier: aws.String(clusterID),
		Engine:              aws.String("docdb"),
		MasterUsername:      aws.String("admin"),
		MasterUserPassword:  aws.String("password123"),
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteDBCluster(context.Background(), &docdb.DeleteDBClusterInput{
			DBClusterIdentifier: aws.String(clusterID),
			SkipFinalSnapshot:   aws.Bool(true),
		})
	})

	// Attempt to create duplicate cluster.
	_, err = client.CreateDBCluster(ctx, &docdb.CreateDBClusterInput{
		DBClusterIdentifier: aws.String(clusterID),
		Engine:              aws.String("docdb"),
		MasterUsername:      aws.String("admin"),
		MasterUserPassword:  aws.String("password123"),
	})
	if err == nil {
		t.Error("expected error for duplicate cluster")
	}
}

// docDBError is the error code, HTTP status and message of a failed DocumentDB
// call, recorded in goldens.
type docDBError struct {
	Code       string
	HTTPStatus int
	Message    string
}

// docDBErrorOf returns the details of err, which must be a DocumentDB API error.
func docDBErrorOf(t *testing.T, err error) *docDBError {
	t.Helper()

	var apiErr smithy.APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("expected an API error, got %v", err)
	}

	var respErr *awshttp.ResponseError
	if !errors.As(err, &respErr) {
		t.Fatalf("no HTTP response in %v", err)
	}

	return &docDBError{Code: apiErr.ErrorCode(), HTTPStatus: respErr.HTTPStatusCode(), Message: apiErr.ErrorMessage()}
}

func TestDocDB_ErrorCodes(t *testing.T) {
	t.Parallel()

	client := newDocDBClient(t)
	ctx := t.Context()

	instanceID := "test-docdb-error-codes-instance"
	clusterID := "test-docdb-error-codes-cluster"

	t.Cleanup(func() {
		_, _ = client.DeleteDBInstance(context.Background(), &docdb.DeleteDBInstanceInput{DBInstanceIdentifier: aws.String(instanceID)})
		_, _ = client.DeleteDBCluster(context.Background(), &docdb.DeleteDBClusterInput{DBClusterIdentifier: aws.String(clusterID), SkipFinalSnapshot: aws.Bool(true)})
	})

	createCluster := func() error {
		_, err := client.CreateDBCluster(ctx, &docdb.CreateDBClusterInput{
			DBClusterIdentifier: aws.String(clusterID),
			Engine:              aws.String("docdb"),
			MasterUsername:      aws.String("admin"),
			MasterUserPassword:  aws.String("password123"),
		})

		return err
	}
	createInstance := func() error {
		_, err := client.CreateDBInstance(ctx, &docdb.CreateDBInstanceInput{
			DBInstanceIdentifier: aws.String(instanceID),
			DBInstanceClass:      aws.String("db.t3.medium"),
			Engine:               aws.String("docdb"),
			DBClusterIdentifier:  aws.String(clusterID),
		})

		return err
	}

	_, missingInstanceErr := client.DescribeDBInstances(ctx, &docdb.DescribeDBInstancesInput{DBInstanceIdentifier: aws.String(instanceID)})
	if missingInstanceErr == nil {
		t.Fatal("expected error when describing a missing instance, got nil")
	}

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

	var exists *types.DBInstanceAlreadyExistsFault

	duplicateInstanceErr := createInstance()
	if !errors.As(duplicateInstanceErr, &exists) {
		t.Errorf("expected *types.DBInstanceAlreadyExistsFault, got %T: %v", duplicateInstanceErr, duplicateInstanceErr)
	}

	_, missingClusterErr := client.DescribeDBClusters(ctx, &docdb.DescribeDBClustersInput{DBClusterIdentifier: aws.String("test-docdb-error-codes-missing-cluster")})

	cases := []struct {
		name string
		err  error
	}{
		{name: "instance_missing", err: missingInstanceErr},
		{name: "instance_duplicate", err: duplicateInstanceErr},
		{name: "cluster_missing", err: missingClusterErr},
		{name: "cluster_duplicate", err: createCluster()},
	}

	errs := make(map[string]*docDBError, len(cases))

	for _, tc := range cases {
		if tc.err == nil {
			t.Fatalf("%s: expected an error, got nil", tc.name)
		}

		errs[tc.name] = docDBErrorOf(t, tc.err)
	}

	golden.New(t).Assert(t.Name(), errs)
}

func TestDocDB_DescribeGlobalClusters(t *testing.T) {
	client := newDocDBClient(t)
	ctx := t.Context()

	out, err := client.DescribeGlobalClusters(ctx, &docdb.DescribeGlobalClustersInput{})
	if err != nil {
		t.Fatalf("failed to describe global clusters: %v", err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name(), out)

	_, missingErr := client.DescribeGlobalClusters(ctx, &docdb.DescribeGlobalClustersInput{GlobalClusterIdentifier: aws.String("test-docdb-global-missing")})

	golden.New(t).Assert(t.Name()+"_missing", docDBErrorOf(t, missingErr))
}

func TestDocDB_ModifyClusterSettings(t *testing.T) {
	client := newDocDBClient(t)
	ctx := t.Context()

	clusterID := "test-docdb-settings-cluster"

	t.Cleanup(func() {
		_, _ = client.DeleteDBCluster(context.Background(), &docdb.DeleteDBClusterInput{DBClusterIdentifier: aws.String(clusterID), SkipFinalSnapshot: aws.Bool(true)})
	})

	g := golden.New(t, golden.WithIgnoreFields("Endpoint", "ReaderEndpoint", "ClusterCreateTime", "ResultMetadata"))

	created, err := client.CreateDBCluster(ctx, &docdb.CreateDBClusterInput{
		DBClusterIdentifier:         aws.String(clusterID),
		Engine:                      aws.String("docdb"),
		MasterUsername:              aws.String("admin"),
		MasterUserPassword:          aws.String("password123"),
		AvailabilityZones:           []string{"us-east-1a"},
		BackupRetentionPeriod:       aws.Int32(1),
		DBClusterParameterGroupName: aws.String("default.docdb5.0"),
		DBSubnetGroupName:           aws.String("default"),
		EnableCloudwatchLogsExports: []string{"audit"},
		KmsKeyId:                    aws.String("arn:aws:kms:us-east-1:000000000000:key/docdb"),
		PreferredBackupWindow:       aws.String("04:00-05:00"),
		PreferredMaintenanceWindow:  aws.String("mon:06:00-mon:07:00"),
		StorageType:                 aws.String("iopt1"),
		VpcSecurityGroupIds:         []string{"sg-12345678"},
	})
	if err != nil {
		t.Fatalf("failed to create cluster: %v", err)
	}

	g.Assert(t.Name()+"_create", created)

	modified, err := client.ModifyDBCluster(ctx, &docdb.ModifyDBClusterInput{
		DBClusterIdentifier:        aws.String(clusterID),
		ApplyImmediately:           aws.Bool(true),
		BackupRetentionPeriod:      aws.Int32(7),
		PreferredMaintenanceWindow: aws.String("tue:06:00-tue:07:00"),
		VpcSecurityGroupIds:        []string{},
		CloudwatchLogsExportConfiguration: &types.CloudwatchLogsExportConfiguration{
			EnableLogTypes:  []string{"profiler"},
			DisableLogTypes: []string{"audit"},
		},
	})
	if err != nil {
		t.Fatalf("failed to modify cluster: %v", err)
	}

	g.Assert(t.Name()+"_modify", modified)

	described, err := client.DescribeDBClusters(ctx, &docdb.DescribeDBClustersInput{DBClusterIdentifier: aws.String(clusterID)})
	if err != nil {
		t.Fatalf("failed to describe cluster: %v", err)
	}

	g.Assert(t.Name()+"_describe", described)
}

func TestDocDB_ModifyDBInstance(t *testing.T) {
	client := newDocDBClient(t)
	ctx := t.Context()

	clusterID := "test-docdb-modify-instance-cluster"
	instanceID := "test-docdb-modify-instance"

	t.Cleanup(func() {
		_, _ = client.DeleteDBInstance(context.Background(), &docdb.DeleteDBInstanceInput{DBInstanceIdentifier: aws.String(instanceID)})
		_, _ = client.DeleteDBCluster(context.Background(), &docdb.DeleteDBClusterInput{DBClusterIdentifier: aws.String(clusterID), SkipFinalSnapshot: aws.Bool(true)})
	})

	if _, err := client.CreateDBCluster(ctx, &docdb.CreateDBClusterInput{
		DBClusterIdentifier: aws.String(clusterID),
		Engine:              aws.String("docdb"),
	}); err != nil {
		t.Fatalf("failed to create cluster: %v", err)
	}

	g := golden.New(t, golden.WithIgnoreFields("Address", "InstanceCreateTime", "ResultMetadata"))

	created, err := client.CreateDBInstance(ctx, &docdb.CreateDBInstanceInput{
		DBInstanceIdentifier:       aws.String(instanceID),
		DBInstanceClass:            aws.String("db.r5.large"),
		Engine:                     aws.String("docdb"),
		DBClusterIdentifier:        aws.String(clusterID),
		AutoMinorVersionUpgrade:    aws.Bool(true),
		AvailabilityZone:           aws.String("us-east-1a"),
		CopyTagsToSnapshot:         aws.Bool(false),
		PreferredMaintenanceWindow: aws.String("mon:06:00-mon:07:00"),
		PromotionTier:              aws.Int32(0),
	})
	if err != nil {
		t.Fatalf("failed to create instance: %v", err)
	}

	g.Assert(t.Name()+"_create", created)

	modified, err := client.ModifyDBInstance(ctx, &docdb.ModifyDBInstanceInput{
		DBInstanceIdentifier:       aws.String(instanceID),
		ApplyImmediately:           aws.Bool(true),
		AutoMinorVersionUpgrade:    aws.Bool(false),
		CACertificateIdentifier:    aws.String("rds-ca-rsa2048-g1"),
		CopyTagsToSnapshot:         aws.Bool(true),
		DBInstanceClass:            aws.String("db.r5.xlarge"),
		PreferredMaintenanceWindow: aws.String("tue:06:00-tue:07:00"),
		PromotionTier:              aws.Int32(2),
	})
	if err != nil {
		t.Fatalf("failed to modify instance: %v", err)
	}

	g.Assert(t.Name()+"_modify", modified)

	described, err := client.DescribeDBInstances(ctx, &docdb.DescribeDBInstancesInput{DBInstanceIdentifier: aws.String(instanceID)})
	if err != nil {
		t.Fatalf("failed to describe instance: %v", err)
	}

	g.Assert(t.Name()+"_describe", described)

	_, missingErr := client.ModifyDBInstance(ctx, &docdb.ModifyDBInstanceInput{DBInstanceIdentifier: aws.String("test-docdb-modify-missing")})

	golden.New(t).Assert(t.Name()+"_missing", docDBErrorOf(t, missingErr))
}

func TestDocDB_ResourceTags(t *testing.T) {
	client := newDocDBClient(t)
	ctx := t.Context()

	clusterID := "test-docdb-tags-cluster"
	instanceID := "test-docdb-tags-instance"

	t.Cleanup(func() {
		_, _ = client.DeleteDBInstance(context.Background(), &docdb.DeleteDBInstanceInput{DBInstanceIdentifier: aws.String(instanceID)})
		_, _ = client.DeleteDBCluster(context.Background(), &docdb.DeleteDBClusterInput{DBClusterIdentifier: aws.String(clusterID), SkipFinalSnapshot: aws.Bool(true)})
	})

	cluster, err := client.CreateDBCluster(ctx, &docdb.CreateDBClusterInput{
		DBClusterIdentifier: aws.String(clusterID),
		Engine:              aws.String("docdb"),
		Tags:                []types.Tag{{Key: aws.String("tier"), Value: aws.String("1")}},
	})
	if err != nil {
		t.Fatalf("failed to create cluster: %v", err)
	}

	instance, err := client.CreateDBInstance(ctx, &docdb.CreateDBInstanceInput{
		DBInstanceIdentifier: aws.String(instanceID),
		DBInstanceClass:      aws.String("db.r5.large"),
		Engine:               aws.String("docdb"),
		DBClusterIdentifier:  aws.String(clusterID),
		Tags:                 []types.Tag{{Key: aws.String("tier"), Value: aws.String("2")}},
	})
	if err != nil {
		t.Fatalf("failed to create instance: %v", err)
	}

	g := golden.New(t, golden.WithIgnoreFields("ResultMetadata"))

	list := func(name, arn string) {
		t.Helper()

		out, err := client.ListTagsForResource(ctx, &docdb.ListTagsForResourceInput{ResourceName: aws.String(arn)})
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

		added, err := client.AddTagsToResource(ctx, &docdb.AddTagsToResourceInput{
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

		removed, err := client.RemoveTagsFromResource(ctx, &docdb.RemoveTagsFromResourceInput{
			ResourceName: aws.String(arn),
			TagKeys:      []string{"tier", "absent"},
		})
		if err != nil {
			t.Fatalf("failed to remove tags: %v", err)
		}

		g.Assert(t.Name()+"_"+kind+"_remove", removed)
		list(kind+"_removed", arn)
	}
}

func TestDocDB_ResourceTagErrors(t *testing.T) {
	client := newDocDBClient(t)
	ctx := t.Context()

	const missingARN = "arn:aws:rds:us-east-1:000000000000:cluster:test-docdb-tags-missing"

	tags := []types.Tag{{Key: aws.String("owner"), Value: aws.String("kumo")}}

	add := func(arn string, tags []types.Tag) error {
		_, err := client.AddTagsToResource(ctx, &docdb.AddTagsToResourceInput{ResourceName: aws.String(arn), Tags: tags})

		return err
	}
	list := func(arn string) error {
		_, err := client.ListTagsForResource(ctx, &docdb.ListTagsForResourceInput{ResourceName: aws.String(arn)})

		return err
	}
	remove := func(arn string, keys []string) error {
		_, err := client.RemoveTagsFromResource(ctx, &docdb.RemoveTagsFromResourceInput{ResourceName: aws.String(arn), TagKeys: keys})

		return err
	}

	golden.New(t).Assert(t.Name(), map[string]*docDBError{
		"list_missing_cluster":  docDBErrorOf(t, list(missingARN)),
		"list_missing_instance": docDBErrorOf(t, list("arn:aws:rds:us-east-1:000000000000:db:test-docdb-tags-missing")),
		"list_not_rds_arn":      docDBErrorOf(t, list("arn:aws:docdb:us-east-1:000000000000:cluster:test-docdb-tags-missing")),
		"list_other_type":       docDBErrorOf(t, list("arn:aws:rds:us-east-1:000000000000:og:test-docdb-tags-missing")),
		"add_missing_cluster":   docDBErrorOf(t, add(missingARN, tags)),
		"add_no_tags":           docDBErrorOf(t, add(missingARN, []types.Tag{})),
		"add_empty_key":         docDBErrorOf(t, add(missingARN, []types.Tag{{Key: aws.String(""), Value: aws.String("kumo")}})),
		"remove_missing":        docDBErrorOf(t, remove(missingARN, []string{"owner"})),
		"remove_no_keys":        docDBErrorOf(t, remove(missingARN, []string{})),
	})
}

func TestDocDB_Rename(t *testing.T) {
	t.Parallel()

	client := newDocDBClient(t)
	ctx := t.Context()

	clusterID, renamedClusterID := "test-docdb-rename-cluster", "test-docdb-renamed-cluster"
	instanceID, renamedInstanceID := "test-docdb-rename-instance", "test-docdb-renamed-instance"
	otherClusterID, otherInstanceID := "test-docdb-rename-other-cluster", "test-docdb-rename-other-instance"

	t.Cleanup(func() {
		for _, id := range []string{instanceID, renamedInstanceID, otherInstanceID} {
			_, _ = client.DeleteDBInstance(context.Background(), &docdb.DeleteDBInstanceInput{DBInstanceIdentifier: aws.String(id)})
		}

		for _, id := range []string{clusterID, renamedClusterID, otherClusterID} {
			_, _ = client.DeleteDBCluster(context.Background(), &docdb.DeleteDBClusterInput{DBClusterIdentifier: aws.String(id), SkipFinalSnapshot: aws.Bool(true)})
		}
	})

	for cluster, instance := range map[string]string{clusterID: instanceID, otherClusterID: otherInstanceID} {
		if _, err := client.CreateDBCluster(ctx, &docdb.CreateDBClusterInput{
			DBClusterIdentifier: aws.String(cluster),
			Engine:              aws.String("docdb"),
		}); err != nil {
			t.Fatalf("failed to create cluster: %v", err)
		}

		if _, err := client.CreateDBInstance(ctx, &docdb.CreateDBInstanceInput{
			DBInstanceIdentifier: aws.String(instance),
			DBInstanceClass:      aws.String("db.r5.large"),
			Engine:               aws.String("docdb"),
			DBClusterIdentifier:  aws.String(cluster),
		}); err != nil {
			t.Fatalf("failed to create instance: %v", err)
		}
	}

	modifyCluster := func(id, newID string) error {
		_, err := client.ModifyDBCluster(ctx, &docdb.ModifyDBClusterInput{
			DBClusterIdentifier:    aws.String(id),
			NewDBClusterIdentifier: aws.String(newID),
			ApplyImmediately:       aws.Bool(true),
		})

		return err
	}
	modifyInstance := func(id, newID string) error {
		_, err := client.ModifyDBInstance(ctx, &docdb.ModifyDBInstanceInput{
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

	cluster, err := client.DescribeDBClusters(ctx, &docdb.DescribeDBClustersInput{DBClusterIdentifier: aws.String(renamedClusterID)})
	if err != nil {
		t.Fatalf("failed to describe cluster: %v", err)
	}

	instance, err := client.DescribeDBInstances(ctx, &docdb.DescribeDBInstancesInput{DBInstanceIdentifier: aws.String(renamedInstanceID)})
	if err != nil {
		t.Fatalf("failed to describe instance: %v", err)
	}

	_, oldClusterErr := client.DescribeDBClusters(ctx, &docdb.DescribeDBClustersInput{DBClusterIdentifier: aws.String(clusterID)})
	_, oldInstanceErr := client.DescribeDBInstances(ctx, &docdb.DescribeDBInstancesInput{DBInstanceIdentifier: aws.String(instanceID)})

	firstLabel := func(host *string) string {
		label, _, _ := strings.Cut(aws.ToString(host), ".")

		return label
	}

	golden.New(t, golden.WithIgnoreFields("Endpoint", "ReaderEndpoint", "ClusterCreateTime", "InstanceCreateTime", "ResultMetadata")).
		Assert(t.Name(), map[string]any{
			"cluster":          cluster.DBClusters[0],
			"instance":         instance.DBInstances[0],
			"cluster_host":     firstLabel(cluster.DBClusters[0].Endpoint),
			"reader_host":      firstLabel(cluster.DBClusters[0].ReaderEndpoint),
			"instance_host":    firstLabel(instance.DBInstances[0].Endpoint.Address),
			"taken_cluster":    docDBErrorOf(t, takenClusterErr),
			"taken_instance":   docDBErrorOf(t, takenInstanceErr),
			"invalid_cluster":  docDBErrorOf(t, invalidClusterErr),
			"invalid_instance": docDBErrorOf(t, invalidInstanceErr),
			"old_cluster":      docDBErrorOf(t, oldClusterErr),
			"old_instance":     docDBErrorOf(t, oldInstanceErr),
		})
}

func TestDocDB_ClusterPort(t *testing.T) {
	t.Parallel()

	client := newDocDBClient(t)
	ctx := t.Context()

	clusterID := "test-docdb-port-cluster"
	instanceID := "test-docdb-port-instance"

	t.Cleanup(func() {
		_, _ = client.DeleteDBInstance(context.Background(), &docdb.DeleteDBInstanceInput{DBInstanceIdentifier: aws.String(instanceID)})
		_, _ = client.DeleteDBCluster(context.Background(), &docdb.DeleteDBClusterInput{DBClusterIdentifier: aws.String(clusterID), SkipFinalSnapshot: aws.Bool(true)})
	})

	if _, err := client.CreateDBCluster(ctx, &docdb.CreateDBClusterInput{
		DBClusterIdentifier: aws.String(clusterID),
		Engine:              aws.String("docdb"),
		Port:                aws.Int32(9000),
	}); err != nil {
		t.Fatalf("failed to create cluster: %v", err)
	}

	created, err := client.CreateDBInstance(ctx, &docdb.CreateDBInstanceInput{
		DBInstanceIdentifier: aws.String(instanceID),
		DBInstanceClass:      aws.String("db.r5.large"),
		Engine:               aws.String("docdb"),
		DBClusterIdentifier:  aws.String(clusterID),
	})
	if err != nil {
		t.Fatalf("failed to create instance: %v", err)
	}

	if _, err := client.ModifyDBCluster(ctx, &docdb.ModifyDBClusterInput{
		DBClusterIdentifier: aws.String(clusterID),
		Port:                aws.Int32(9001),
	}); err != nil {
		t.Fatalf("failed to modify cluster: %v", err)
	}

	described, err := client.DescribeDBInstances(ctx, &docdb.DescribeDBInstancesInput{DBInstanceIdentifier: aws.String(instanceID)})
	if err != nil {
		t.Fatalf("failed to describe instance: %v", err)
	}

	golden.New(t).Assert(t.Name(), map[string]*int32{
		"created":  created.DBInstance.Endpoint.Port,
		"modified": described.DBInstances[0].Endpoint.Port,
	})
}

func TestDocDB_EmptyNames(t *testing.T) {
	t.Parallel()

	client := newDocDBClient(t)
	ctx := t.Context()

	clusterID := "test-docdb-empty-names-cluster"
	instanceID := "test-docdb-empty-names-instance"

	t.Cleanup(func() {
		_, _ = client.DeleteDBInstance(context.Background(), &docdb.DeleteDBInstanceInput{DBInstanceIdentifier: aws.String(instanceID)})
		_, _ = client.DeleteDBCluster(context.Background(), &docdb.DeleteDBClusterInput{DBClusterIdentifier: aws.String(clusterID), SkipFinalSnapshot: aws.Bool(true)})
	})

	cluster, err := client.CreateDBCluster(ctx, &docdb.CreateDBClusterInput{
		DBClusterIdentifier:         aws.String(clusterID),
		Engine:                      aws.String("docdb"),
		DBClusterParameterGroupName: aws.String(""),
		DBSubnetGroupName:           aws.String(""),
		VpcSecurityGroupIds:         []string{""},
	})
	if err != nil {
		t.Fatalf("failed to create cluster: %v", err)
	}

	instance, err := client.CreateDBInstance(ctx, &docdb.CreateDBInstanceInput{
		DBInstanceIdentifier:       aws.String(instanceID),
		DBInstanceClass:            aws.String("db.r5.large"),
		Engine:                     aws.String("docdb"),
		DBClusterIdentifier:        aws.String(clusterID),
		AvailabilityZone:           aws.String(""),
		PreferredMaintenanceWindow: aws.String(""),
	})
	if err != nil {
		t.Fatalf("failed to create instance: %v", err)
	}

	golden.New(t, golden.WithIgnoreFields("Endpoint", "ReaderEndpoint", "ClusterCreateTime", "InstanceCreateTime", "ResultMetadata")).
		Assert(t.Name(), map[string]any{"cluster": cluster.DBCluster, "instance": instance.DBInstance})
}

func TestDocDB_SettingRangeErrors(t *testing.T) {
	t.Parallel()

	client := newDocDBClient(t)
	ctx := t.Context()

	clusterID := "test-docdb-range-cluster"
	instanceID := "test-docdb-range-instance"

	t.Cleanup(func() {
		_, _ = client.DeleteDBInstance(context.Background(), &docdb.DeleteDBInstanceInput{DBInstanceIdentifier: aws.String(instanceID)})
		_, _ = client.DeleteDBCluster(context.Background(), &docdb.DeleteDBClusterInput{DBClusterIdentifier: aws.String(clusterID), SkipFinalSnapshot: aws.Bool(true)})
	})

	createCluster := &docdb.CreateDBClusterInput{
		DBClusterIdentifier: aws.String(clusterID),
		Engine:              aws.String("docdb"),
		Port:                aws.Int32(80),
	}
	_, createPortErr := client.CreateDBCluster(ctx, createCluster)

	createCluster.Port, createCluster.BackupRetentionPeriod = nil, aws.Int32(0)
	_, createRetentionErr := client.CreateDBCluster(ctx, createCluster)

	createCluster.BackupRetentionPeriod = nil
	if _, err := client.CreateDBCluster(ctx, createCluster); err != nil {
		t.Fatalf("failed to create cluster: %v", err)
	}

	createInstance := &docdb.CreateDBInstanceInput{
		DBInstanceIdentifier: aws.String(instanceID),
		DBInstanceClass:      aws.String("db.r5.large"),
		Engine:               aws.String("docdb"),
		DBClusterIdentifier:  aws.String(clusterID),
		PromotionTier:        aws.Int32(16),
	}
	_, createTierErr := client.CreateDBInstance(ctx, createInstance)

	createInstance.PromotionTier = nil
	if _, err := client.CreateDBInstance(ctx, createInstance); err != nil {
		t.Fatalf("failed to create instance: %v", err)
	}

	_, modifyPortErr := client.ModifyDBCluster(ctx, &docdb.ModifyDBClusterInput{
		DBClusterIdentifier: aws.String(clusterID),
		Port:                aws.Int32(65536),
	})
	_, modifyRetentionErr := client.ModifyDBCluster(ctx, &docdb.ModifyDBClusterInput{
		DBClusterIdentifier:   aws.String(clusterID),
		BackupRetentionPeriod: aws.Int32(36),
	})
	_, modifyTierErr := client.ModifyDBInstance(ctx, &docdb.ModifyDBInstanceInput{
		DBInstanceIdentifier: aws.String(instanceID),
		PromotionTier:        aws.Int32(-1),
	})

	golden.New(t).Assert(t.Name(), map[string]*docDBError{
		"create_port":      docDBErrorOf(t, createPortErr),
		"create_retention": docDBErrorOf(t, createRetentionErr),
		"create_tier":      docDBErrorOf(t, createTierErr),
		"modify_port":      docDBErrorOf(t, modifyPortErr),
		"modify_retention": docDBErrorOf(t, modifyRetentionErr),
		"modify_tier":      docDBErrorOf(t, modifyTierErr),
	})
}

func TestDocDB_MissingParameter(t *testing.T) {
	t.Parallel()

	client := newDocDBClient(t)
	ctx := t.Context()

	// The SDK rejects missing required parameters before sending, so drop its
	// validation to exercise the server.
	skipValidation := func(o *docdb.Options) {
		o.APIOptions = append(o.APIOptions, func(stack *middleware.Stack) error {
			_, err := stack.Initialize.Remove("OperationInputValidation")

			return err
		})
	}

	_, clusterErr := client.CreateDBCluster(ctx, &docdb.CreateDBClusterInput{Engine: aws.String("docdb")}, skipValidation)
	_, instanceErr := client.CreateDBInstance(ctx, &docdb.CreateDBInstanceInput{
		DBInstanceIdentifier: aws.String("test-docdb-missing-class-instance"),
		Engine:               aws.String("docdb"),
		DBClusterIdentifier:  aws.String("test-docdb-missing-class-cluster"),
	}, skipValidation)

	cases := []struct {
		name string
		err  error
	}{
		{name: "cluster_identifier", err: clusterErr},
		{name: "instance_class", err: instanceErr},
	}

	errs := make(map[string]*docDBError, len(cases))

	for _, tc := range cases {
		if tc.err == nil {
			t.Fatalf("%s: expected an error, got nil", tc.name)
		}

		errs[tc.name] = docDBErrorOf(t, tc.err)
	}

	golden.New(t).Assert(t.Name(), errs)
}
