//go:build integration

package integration

import (
	"context"
	"errors"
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
