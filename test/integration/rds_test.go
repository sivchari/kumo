//go:build integration

package integration

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	awshttp "github.com/aws/aws-sdk-go-v2/aws/transport/http"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	"github.com/aws/aws-sdk-go-v2/service/rds"
	"github.com/aws/aws-sdk-go-v2/service/rds/types"
	"github.com/aws/smithy-go"
	"github.com/aws/smithy-go/middleware"
	"github.com/sivchari/golden"
)

func newRDSClient(t *testing.T) *rds.Client {
	t.Helper()

	return rds.NewFromConfig(awsConfig(t), func(o *rds.Options) {
		o.BaseEndpoint = aws.String(testEndpoint())
	})
}

// assertCreatedJustNow fails t unless created, the creation time of a resource
// made by this test, is the current time.
func assertCreatedJustNow(t *testing.T, created *time.Time) {
	t.Helper()

	if age := time.Since(aws.ToTime(created)); age < -time.Minute || age > time.Minute {
		t.Errorf("creation time %v is %v old, want now", aws.ToTime(created), age)
	}
}

// Every setting given to a create or a modify is what a describe reads back.
func TestRDS_DBInstanceSettings(t *testing.T) {
	client := newRDSClient(t)
	ctx := t.Context()

	instanceID := "test-settings-db-instance"

	t.Cleanup(func() {
		_, _ = client.DeleteDBInstance(context.Background(), &rds.DeleteDBInstanceInput{
			DBInstanceIdentifier: aws.String(instanceID),
			SkipFinalSnapshot:    aws.Bool(true),
		})
	})

	g := golden.New(t, golden.WithIgnoreFields("DBInstanceArn", "DbiResourceId", "InstanceCreateTime", "Address", "ResultMetadata"))
	describe := func(step string) {
		t.Helper()

		out, err := client.DescribeDBInstances(ctx, &rds.DescribeDBInstancesInput{DBInstanceIdentifier: aws.String(instanceID)})
		if err != nil {
			t.Fatal(err)
		}

		assertCreatedJustNow(t, out.DBInstances[0].InstanceCreateTime)
		g.Assert(t.Name()+step, out)
	}

	if _, err := client.CreateDBInstance(ctx, &rds.CreateDBInstanceInput{
		DBInstanceIdentifier:       aws.String(instanceID),
		DBInstanceClass:            aws.String("db.t3.micro"),
		Engine:                     aws.String("mysql"),
		EngineVersion:              aws.String("8.0.36"),
		MasterUsername:             aws.String("admin"),
		MasterUserPassword:         aws.String("password123"),
		DBName:                     aws.String("app"),
		AllocatedStorage:           aws.Int32(50),
		StorageType:                aws.String("io1"),
		AvailabilityZone:           aws.String("us-east-1c"),
		BackupRetentionPeriod:      aws.Int32(3),
		PreferredBackupWindow:      aws.String("04:00-05:00"),
		PreferredMaintenanceWindow: aws.String("mon:06:00-mon:07:00"),
		PubliclyAccessible:         aws.Bool(true),
		StorageEncrypted:           aws.Bool(true),
		AutoMinorVersionUpgrade:    aws.Bool(false),
		CopyTagsToSnapshot:         aws.Bool(true),
		VpcSecurityGroupIds:        []string{"sg-11111111"},

		Port:                            aws.Int32(3310),
		Iops:                            aws.Int32(3000),
		MaxAllocatedStorage:             aws.Int32(200),
		KmsKeyId:                        aws.String("arn:aws:kms:us-east-1:123456789012:key/settings"),
		EnableIAMDatabaseAuthentication: aws.Bool(true),
		EnableCloudwatchLogsExports:     []string{"error", "general"},
		MonitoringInterval:              aws.Int32(60),
		MonitoringRoleArn:               aws.String("arn:aws:iam::123456789012:role/monitoring"),
		EnablePerformanceInsights:       aws.Bool(true),
		PerformanceInsightsKMSKeyId:     aws.String("arn:aws:kms:us-east-1:123456789012:key/insights"),
		DatabaseInsightsMode:            types.DatabaseInsightsModeStandard,
		CACertificateIdentifier:         aws.String("rds-ca-ecc384-g1"),
		NetworkType:                     aws.String("DUAL"),
		DedicatedLogVolume:              aws.Bool(true),
		CharacterSetName:                aws.String("utf8mb4"),
		NcharCharacterSetName:           aws.String("AL16UTF16"),
		Timezone:                        aws.String("UTC"),
		EngineLifecycleSupport:          aws.String("open-source-rds-extended-support-disabled"),
	}); err != nil {
		t.Fatal(err)
	}

	describe("_created")

	if _, err := client.ModifyDBInstance(ctx, &rds.ModifyDBInstanceInput{
		DBInstanceIdentifier:       aws.String(instanceID),
		DBInstanceClass:            aws.String("db.t3.small"),
		EngineVersion:              aws.String("8.4.3"),
		AllocatedStorage:           aws.Int32(100),
		StorageType:                aws.String("gp3"),
		MultiAZ:                    aws.Bool(true),
		BackupRetentionPeriod:      aws.Int32(7),
		PreferredBackupWindow:      aws.String("02:00-03:00"),
		PreferredMaintenanceWindow: aws.String("tue:06:00-tue:07:00"),
		PubliclyAccessible:         aws.Bool(false),
		AutoMinorVersionUpgrade:    aws.Bool(true),
		CopyTagsToSnapshot:         aws.Bool(false),
		PromotionTier:              aws.Int32(2),
		VpcSecurityGroupIds:        []string{"sg-22222222", "sg-33333333"},
		ApplyImmediately:           aws.Bool(true),

		DBPortNumber:                       aws.Int32(3320),
		StorageThroughput:                  aws.Int32(500),
		MaxAllocatedStorage:                aws.Int32(300),
		EnableIAMDatabaseAuthentication:    aws.Bool(false),
		MonitoringInterval:                 aws.Int32(0),
		PerformanceInsightsRetentionPeriod: aws.Int32(731),
		CloudwatchLogsExportConfiguration: &types.CloudwatchLogsExportConfiguration{
			EnableLogTypes:  []string{"slowquery"},
			DisableLogTypes: []string{"general"},
		},
	}); err != nil {
		t.Fatal(err)
	}

	describe("_modified")

	// A modify that names a setting alone leaves the others.
	if _, err := client.ModifyDBInstance(ctx, &rds.ModifyDBInstanceInput{
		DBInstanceIdentifier: aws.String(instanceID),
		DeletionProtection:   aws.Bool(false),
		ApplyImmediately:     aws.Bool(true),
	}); err != nil {
		t.Fatal(err)
	}

	describe("_kept")

	// Each engine listens on its own port, and ports and retention periods
	// have ranges.
	oracleID := instanceID + "-oracle"

	t.Cleanup(func() {
		_, _ = client.DeleteDBInstance(context.Background(), &rds.DeleteDBInstanceInput{
			DBInstanceIdentifier: aws.String(oracleID),
			SkipFinalSnapshot:    aws.Bool(true),
		})
	})

	oracle, err := client.CreateDBInstance(ctx, &rds.CreateDBInstanceInput{
		DBInstanceIdentifier:  aws.String(oracleID),
		DBInstanceClass:       aws.String("db.t3.small"),
		Engine:                aws.String("oracle-se2-cdb"),
		BackupRetentionPeriod: aws.Int32(0),
	})
	if err != nil {
		t.Fatal(err)
	}

	_, portErr := client.ModifyDBInstance(ctx, &rds.ModifyDBInstanceInput{
		DBInstanceIdentifier: aws.String(instanceID),
		DBPortNumber:         aws.Int32(80),
	})
	_, retentionErr := client.ModifyDBInstance(ctx, &rds.ModifyDBInstanceInput{
		DBInstanceIdentifier:  aws.String(instanceID),
		BackupRetentionPeriod: aws.Int32(36),
	})

	golden.New(t).Assert(t.Name()+"_bounds", map[string]any{
		"oracle_port":      oracle.DBInstance.Endpoint.Port,
		"oracle_retention": oracle.DBInstance.BackupRetentionPeriod,
		"port":             rdsErrorOf(t, portErr),
		"retention":        rdsErrorOf(t, retentionErr),
	})
}

func TestRDS_Rename(t *testing.T) {
	client := newRDSClient(t)
	ctx := t.Context()

	clusterID, renamedClusterID := "test-rds-rename-cluster", "test-rds-renamed-cluster"
	instanceID, renamedInstanceID := "test-rds-rename-instance", "test-rds-renamed-instance"
	otherClusterID, otherInstanceID := "test-rds-rename-other-cluster", "test-rds-rename-other-instance"

	t.Cleanup(func() {
		for _, id := range []string{instanceID, renamedInstanceID, otherInstanceID} {
			_, _ = client.DeleteDBInstance(context.Background(), &rds.DeleteDBInstanceInput{DBInstanceIdentifier: aws.String(id), SkipFinalSnapshot: aws.Bool(true)})
		}

		for _, id := range []string{clusterID, renamedClusterID, otherClusterID} {
			_, _ = client.DeleteDBCluster(context.Background(), &rds.DeleteDBClusterInput{DBClusterIdentifier: aws.String(id), SkipFinalSnapshot: aws.Bool(true)})
		}
	})

	for cluster, instance := range map[string]string{clusterID: instanceID, otherClusterID: otherInstanceID} {
		if _, err := client.CreateDBCluster(ctx, &rds.CreateDBClusterInput{
			DBClusterIdentifier: aws.String(cluster),
			Engine:              aws.String("aurora-postgresql"),
			Tags:                []types.Tag{{Key: aws.String("env"), Value: aws.String("test")}},
		}); err != nil {
			t.Fatalf("failed to create cluster: %v", err)
		}

		if _, err := client.CreateDBInstance(ctx, &rds.CreateDBInstanceInput{
			DBInstanceIdentifier: aws.String(instance),
			DBInstanceClass:      aws.String("db.t3.micro"),
			Engine:               aws.String("postgres"),
		}); err != nil {
			t.Fatalf("failed to create instance: %v", err)
		}
	}

	modifyCluster := func(id, newID string) error {
		_, err := client.ModifyDBCluster(ctx, &rds.ModifyDBClusterInput{
			DBClusterIdentifier:    aws.String(id),
			NewDBClusterIdentifier: aws.String(newID),
			ApplyImmediately:       aws.Bool(true),
		})

		return err
	}
	modifyInstance := func(id, newID string) error {
		_, err := client.ModifyDBInstance(ctx, &rds.ModifyDBInstanceInput{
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

	cluster, err := client.DescribeDBClusters(ctx, &rds.DescribeDBClustersInput{DBClusterIdentifier: aws.String(renamedClusterID)})
	if err != nil {
		t.Fatalf("failed to describe cluster: %v", err)
	}

	instance, err := client.DescribeDBInstances(ctx, &rds.DescribeDBInstancesInput{DBInstanceIdentifier: aws.String(renamedInstanceID)})
	if err != nil {
		t.Fatalf("failed to describe instance: %v", err)
	}

	tags, err := client.ListTagsForResource(ctx, &rds.ListTagsForResourceInput{ResourceName: cluster.DBClusters[0].DBClusterArn})
	if err != nil {
		t.Fatalf("failed to list tags: %v", err)
	}

	_, oldClusterErr := client.DescribeDBClusters(ctx, &rds.DescribeDBClustersInput{DBClusterIdentifier: aws.String(clusterID)})
	_, oldInstanceErr := client.DescribeDBInstances(ctx, &rds.DescribeDBInstancesInput{DBInstanceIdentifier: aws.String(instanceID)})

	firstLabel := func(host *string) string {
		label, _, _ := strings.Cut(aws.ToString(host), ".")

		return label
	}

	golden.New(t, golden.WithIgnoreFields("Endpoint", "ReaderEndpoint", "ClusterCreateTime", "InstanceCreateTime", "DbiResourceId", "DbClusterResourceId", "ResultMetadata")).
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

func TestRDS_StartAndStopDBInstance(t *testing.T) {
	client := newRDSClient(t)
	ctx := t.Context()

	instanceID := "test-start-stop-db-instance"

	// Create DB instance
	_, err := client.CreateDBInstance(ctx, &rds.CreateDBInstanceInput{
		DBInstanceIdentifier: aws.String(instanceID),
		DBInstanceClass:      aws.String("db.t3.micro"),
		Engine:               aws.String("mysql"),
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteDBInstance(context.Background(), &rds.DeleteDBInstanceInput{
			DBInstanceIdentifier: aws.String(instanceID),
			SkipFinalSnapshot:    aws.Bool(true),
		})
	})

	status := func() string {
		out, err := client.DescribeDBInstances(ctx, &rds.DescribeDBInstancesInput{DBInstanceIdentifier: aws.String(instanceID)})
		if err != nil {
			t.Fatal(err)
		}

		return aws.ToString(out.DBInstances[0].DBInstanceStatus)
	}

	stopped, err := client.StopDBInstance(ctx, &rds.StopDBInstanceInput{DBInstanceIdentifier: aws.String(instanceID)})
	if err != nil {
		t.Fatal(err)
	}

	whileStopped := status()

	_, stopAgainErr := client.StopDBInstance(ctx, &rds.StopDBInstanceInput{DBInstanceIdentifier: aws.String(instanceID)})

	started, err := client.StartDBInstance(ctx, &rds.StartDBInstanceInput{DBInstanceIdentifier: aws.String(instanceID)})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t).Assert(t.Name(), map[string]any{
		"stop":          stopped.DBInstance.DBInstanceStatus,
		"while_stopped": whileStopped,
		"stop_again":    rdsErrorOf(t, stopAgainErr),
		"start":         started.DBInstance.DBInstanceStatus,
		"once_started":  status(),
	})
}

// Every setting given to a create or a modify is what a describe reads back.
func TestRDS_DBClusterSettings(t *testing.T) {
	client := newRDSClient(t)
	ctx := t.Context()

	clusterID := "test-settings-db-cluster"

	t.Cleanup(func() {
		_, _ = client.DeleteDBCluster(context.Background(), &rds.DeleteDBClusterInput{
			DBClusterIdentifier: aws.String(clusterID),
			SkipFinalSnapshot:   aws.Bool(true),
		})
	})

	g := golden.New(t, golden.WithIgnoreFields("DBClusterArn", "DbClusterResourceId", "ClusterCreateTime", "Endpoint", "ReaderEndpoint", "ResultMetadata"))
	describe := func(step string) {
		t.Helper()

		out, err := client.DescribeDBClusters(ctx, &rds.DescribeDBClustersInput{DBClusterIdentifier: aws.String(clusterID)})
		if err != nil {
			t.Fatal(err)
		}

		cluster := out.DBClusters[0]
		assertCreatedJustNow(t, cluster.ClusterCreateTime)

		for _, host := range []string{aws.ToString(cluster.Endpoint), aws.ToString(cluster.ReaderEndpoint)} {
			if !strings.HasPrefix(host, clusterID) {
				t.Errorf("endpoint %q does not name the cluster", host)
			}
		}

		g.Assert(t.Name()+step, out)
	}

	if _, err := client.CreateDBCluster(ctx, &rds.CreateDBClusterInput{
		DBClusterIdentifier: aws.String(clusterID),
		Engine:              aws.String("aurora-mysql"),
		EngineVersion:       aws.String("8.0.mysql_aurora.3.05.2"),
		EngineMode:          aws.String("serverless"),
		MasterUsername:      aws.String("admin"),
		MasterUserPassword:  aws.String("password123"),
		DatabaseName:        aws.String("app"),
		AllocatedStorage:    aws.Int32(30),
		AvailabilityZones:   []string{"us-east-1b", "us-east-1c"},
		VpcSecurityGroupIds: []string{"sg-11111111"},
		StorageEncrypted:    aws.Bool(true),
		CopyTagsToSnapshot:  aws.Bool(true),

		BackupRetentionPeriod:           aws.Int32(5),
		PreferredBackupWindow:           aws.String("04:00-05:00"),
		PreferredMaintenanceWindow:      aws.String("Mon:06:00-Mon:07:00"),
		KmsKeyId:                        aws.String("arn:aws:kms:us-east-1:123456789012:key/settings"),
		EnableIAMDatabaseAuthentication: aws.Bool(true),
		StorageType:                     aws.String("aurora-iopt1"),
		EnableCloudwatchLogsExports:     []string{"audit", "error"},
		EnableHttpEndpoint:              aws.Bool(true),
		AutoMinorVersionUpgrade:         aws.Bool(false),
		BacktrackWindow:                 aws.Int64(3600),
		NetworkType:                     aws.String("DUAL"),
		MonitoringInterval:              aws.Int32(30),
		MonitoringRoleArn:               aws.String("arn:aws:iam::123456789012:role/monitoring"),
		EnablePerformanceInsights:       aws.Bool(true),
		ServerlessV2ScalingConfiguration: &types.ServerlessV2ScalingConfiguration{
			MinCapacity: aws.Float64(0.5),
			MaxCapacity: aws.Float64(4),
		},
	}); err != nil {
		t.Fatal(err)
	}

	describe("_created")

	if _, err := client.ModifyDBCluster(ctx, &rds.ModifyDBClusterInput{
		DBClusterIdentifier: aws.String(clusterID),
		Port:                aws.Int32(3310),
		VpcSecurityGroupIds: []string{"sg-22222222", "sg-33333333"},
		CopyTagsToSnapshot:  aws.Bool(false),
		ApplyImmediately:    aws.Bool(true),

		BackupRetentionPeriod:           aws.Int32(10),
		EnableIAMDatabaseAuthentication: aws.Bool(false),
		StorageType:                     aws.String("aurora"),
		EnableHttpEndpoint:              aws.Bool(false),
		CloudwatchLogsExportConfiguration: &types.CloudwatchLogsExportConfiguration{
			EnableLogTypes:  []string{"slowquery"},
			DisableLogTypes: []string{"audit"},
		},
		ServerlessV2ScalingConfiguration: &types.ServerlessV2ScalingConfiguration{
			MinCapacity:           aws.Float64(1),
			MaxCapacity:           aws.Float64(8),
			SecondsUntilAutoPause: aws.Int32(600),
		},
	}); err != nil {
		t.Fatal(err)
	}

	describe("_modified")

	// An instance of the cluster reports what it takes from it.
	memberID, multiAZID := clusterID+"-member", clusterID+"-multi-az"

	t.Cleanup(func() {
		_, _ = client.DeleteDBInstance(context.Background(), &rds.DeleteDBInstanceInput{
			DBInstanceIdentifier: aws.String(memberID),
			SkipFinalSnapshot:    aws.Bool(true),
		})
		_, _ = client.DeleteDBCluster(context.Background(), &rds.DeleteDBClusterInput{
			DBClusterIdentifier: aws.String(multiAZID),
			SkipFinalSnapshot:   aws.Bool(true),
		})
	})

	member, err := client.CreateDBInstance(ctx, &rds.CreateDBInstanceInput{
		DBInstanceIdentifier: aws.String(memberID),
		DBInstanceClass:      aws.String("db.serverless"),
		Engine:               aws.String("aurora-mysql"),
		DBClusterIdentifier:  aws.String(clusterID),
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("DBInstanceArn", "DbiResourceId", "InstanceCreateTime", "Address", "ResultMetadata")).
		Assert(t.Name()+"_member", member)

	multiAZ, err := client.CreateDBCluster(ctx, &rds.CreateDBClusterInput{
		DBClusterIdentifier:    aws.String(multiAZID),
		Engine:                 aws.String("postgres"),
		DBClusterInstanceClass: aws.String("db.m5d.large"),
		AllocatedStorage:       aws.Int32(100),
		Iops:                   aws.Int32(1000),
		PubliclyAccessible:     aws.Bool(false),
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("DBClusterArn", "DbClusterResourceId", "ClusterCreateTime", "Endpoint", "ReaderEndpoint", "ResultMetadata")).
		Assert(t.Name()+"_multi_az", multiAZ)

	_, portErr := client.ModifyDBCluster(ctx, &rds.ModifyDBClusterInput{DBClusterIdentifier: aws.String(clusterID), Port: aws.Int32(80)})
	_, retentionErr := client.ModifyDBCluster(ctx, &rds.ModifyDBClusterInput{
		DBClusterIdentifier:   aws.String(clusterID),
		BackupRetentionPeriod: aws.Int32(0),
	})

	golden.New(t).Assert(t.Name()+"_bounds", map[string]any{
		"port":      rdsErrorOf(t, portErr),
		"retention": rdsErrorOf(t, retentionErr),
	})
}

func TestRDS_DeletionProtection(t *testing.T) {
	client := newRDSClient(t)
	ctx := t.Context()

	clusterID := "test-rds-protected-cluster"
	instanceID := "test-rds-protected-instance"
	auroraInstanceID := "test-rds-protected-aurora-instance"

	protect := func(ctx context.Context, protected bool) error {
		_, clusterErr := client.ModifyDBCluster(ctx, &rds.ModifyDBClusterInput{
			DBClusterIdentifier: aws.String(clusterID),
			DeletionProtection:  aws.Bool(protected),
			ApplyImmediately:    aws.Bool(true),
		})
		_, instanceErr := client.ModifyDBInstance(ctx, &rds.ModifyDBInstanceInput{
			DBInstanceIdentifier: aws.String(instanceID),
			DeletionProtection:   aws.Bool(protected),
			ApplyImmediately:     aws.Bool(true),
		})

		return errors.Join(clusterErr, instanceErr)
	}
	deleteCluster := func(ctx context.Context) (*rds.DeleteDBClusterOutput, error) {
		return client.DeleteDBCluster(ctx, &rds.DeleteDBClusterInput{DBClusterIdentifier: aws.String(clusterID), SkipFinalSnapshot: aws.Bool(true)})
	}
	deleteInstance := func(ctx context.Context, id string) (*rds.DeleteDBInstanceOutput, error) {
		return client.DeleteDBInstance(ctx, &rds.DeleteDBInstanceInput{DBInstanceIdentifier: aws.String(id), SkipFinalSnapshot: aws.Bool(true)})
	}

	t.Cleanup(func() {
		_ = protect(context.Background(), false)
		_, _ = deleteInstance(context.Background(), instanceID)
		_, _ = deleteInstance(context.Background(), auroraInstanceID)
		_, _ = deleteCluster(context.Background())
	})

	if _, err := client.CreateDBCluster(ctx, &rds.CreateDBClusterInput{
		DBClusterIdentifier: aws.String(clusterID),
		Engine:              aws.String("aurora-postgresql"),
		DeletionProtection:  aws.Bool(true),
	}); err != nil {
		t.Fatalf("failed to create cluster: %v", err)
	}

	for id, engine := range map[string]string{instanceID: "postgres", auroraInstanceID: "aurora-postgresql"} {
		if _, err := client.CreateDBInstance(ctx, &rds.CreateDBInstanceInput{
			DBInstanceIdentifier: aws.String(id),
			DBInstanceClass:      aws.String("db.t3.micro"),
			Engine:               aws.String(engine),
			DeletionProtection:   aws.Bool(true),
		}); err != nil {
			t.Fatalf("failed to create instance: %v", err)
		}
	}

	_, clusterErr := deleteCluster(ctx)
	_, instanceErr := deleteInstance(ctx, instanceID)

	cluster, err := client.DescribeDBClusters(ctx, &rds.DescribeDBClustersInput{DBClusterIdentifier: aws.String(clusterID)})
	if err != nil {
		t.Fatalf("failed to describe cluster: %v", err)
	}

	instance, err := client.DescribeDBInstances(ctx, &rds.DescribeDBInstancesInput{DBInstanceIdentifier: aws.String(instanceID)})
	if err != nil {
		t.Fatalf("failed to describe instance: %v", err)
	}

	// Aurora instances are not protected, whatever they were created with.
	if _, err := deleteInstance(ctx, auroraInstanceID); err != nil {
		t.Fatalf("failed to delete the aurora instance: %v", err)
	}

	if err := protect(ctx, false); err != nil {
		t.Fatalf("failed to turn protection off: %v", err)
	}

	deletedCluster, err := deleteCluster(ctx)
	if err != nil {
		t.Fatalf("failed to delete cluster: %v", err)
	}

	deletedInstance, err := deleteInstance(ctx, instanceID)
	if err != nil {
		t.Fatalf("failed to delete instance: %v", err)
	}

	golden.New(t).Assert(t.Name(), map[string]any{
		"cluster_error":      rdsErrorOf(t, clusterErr),
		"instance_error":     rdsErrorOf(t, instanceErr),
		"cluster_protected":  cluster.DBClusters[0].DeletionProtection,
		"cluster_status":     cluster.DBClusters[0].Status,
		"instance_protected": instance.DBInstances[0].DeletionProtection,
		"instance_status":    instance.DBInstances[0].DBInstanceStatus,
		"deleted_cluster":    deletedCluster.DBCluster.Status,
		"deleted_instance":   deletedInstance.DBInstance.DBInstanceStatus,
	})
}

// rdsError is the error code, HTTP status and message of a failed RDS call,
// recorded in goldens.
type rdsError struct {
	Code       string
	HTTPStatus int
	Message    string
}

// rdsErrorOf returns the details of err, which must be an RDS API error.
func rdsErrorOf(t *testing.T, err error) *rdsError {
	t.Helper()

	var apiErr smithy.APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("expected an API error, got %v", err)
	}

	var respErr *awshttp.ResponseError
	if !errors.As(err, &respErr) {
		t.Fatalf("no HTTP response in %v", err)
	}

	return &rdsError{Code: apiErr.ErrorCode(), HTTPStatus: respErr.HTTPStatusCode(), Message: apiErr.ErrorMessage()}
}

// rdsSubnetGroupIgnore lists the dynamic fields of DB subnet group responses.
var rdsSubnetGroupIgnore = []string{"VpcId", "SubnetIdentifier", "DBSubnetGroupArn", "ResultMetadata"}

// createRDSTestNetwork creates a VPC with one subnet in each of zones and
// returns their IDs. Everything is removed when the test ends.
func createRDSTestNetwork(t *testing.T, vpcCIDR string, zones ...string) (string, []string) {
	t.Helper()

	client := newEC2Client(t)
	ctx := t.Context()

	vpc, err := client.CreateVpc(ctx, &ec2.CreateVpcInput{CidrBlock: aws.String(vpcCIDR)})
	if err != nil {
		t.Fatalf("failed to create VPC: %v", err)
	}

	vpcID := *vpc.Vpc.VpcId

	t.Cleanup(func() {
		_, _ = client.DeleteVpc(context.Background(), &ec2.DeleteVpcInput{VpcId: aws.String(vpcID)})
	})

	subnetIDs := make([]string, 0, len(zones))

	for i, zone := range zones {
		subnet, err := client.CreateSubnet(ctx, &ec2.CreateSubnetInput{
			VpcId:            aws.String(vpcID),
			CidrBlock:        aws.String(fmt.Sprintf("%s.%d.0/24", vpcCIDR[:len(vpcCIDR)-len(".0.0/16")], i+1)),
			AvailabilityZone: aws.String(zone),
		})
		if err != nil {
			t.Fatalf("failed to create subnet: %v", err)
		}

		subnetID := *subnet.Subnet.SubnetId
		subnetIDs = append(subnetIDs, subnetID)

		t.Cleanup(func() {
			_, _ = client.DeleteSubnet(context.Background(), &ec2.DeleteSubnetInput{SubnetId: aws.String(subnetID)})
		})
	}

	return vpcID, subnetIDs
}

func deleteRDSSubnetGroupOnCleanup(t *testing.T, client *rds.Client, name string) {
	t.Helper()

	t.Cleanup(func() {
		_, _ = client.DeleteDBSubnetGroup(context.Background(), &rds.DeleteDBSubnetGroupInput{DBSubnetGroupName: aws.String(name)})
	})
}

func TestRDS_DBSubnetGroupLifecycle(t *testing.T) {
	client := newRDSClient(t)
	ctx := t.Context()

	vpcID, subnetIDs := createRDSTestNetwork(t, "10.61.0.0/16", "us-east-1a", "us-east-1b", "us-east-1c")
	groupName := "test-subnet-group-lifecycle"

	deleteRDSSubnetGroupOnCleanup(t, client, groupName)

	createResult, err := client.CreateDBSubnetGroup(ctx, &rds.CreateDBSubnetGroupInput{
		DBSubnetGroupName:        aws.String(groupName),
		DBSubnetGroupDescription: aws.String("123"),
		// A subnet given twice is one subnet of the group.
		SubnetIds: []string{subnetIDs[0], subnetIDs[1], subnetIDs[0]},
		Tags: []types.Tag{
			{Key: aws.String("Name"), Value: aws.String("lifecycle")},
			{Key: aws.String("cost-center"), Value: aws.String("100")},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields(rdsSubnetGroupIgnore...)).Assert(t.Name()+"_create", createResult)

	if got := aws.ToString(createResult.DBSubnetGroup.VpcId); got != vpcID {
		t.Errorf("VpcId = %q, want %q", got, vpcID)
	}

	descResult, err := client.DescribeDBSubnetGroups(ctx, &rds.DescribeDBSubnetGroupsInput{
		DBSubnetGroupName: aws.String(groupName),
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields(rdsSubnetGroupIgnore...)).Assert(t.Name()+"_describe", descResult)

	// Tags given at creation are listed, numeric value included.
	arn := *createResult.DBSubnetGroup.DBSubnetGroupArn

	tagsResult, err := client.ListTagsForResource(ctx, &rds.ListTagsForResourceInput{ResourceName: aws.String(arn)})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_tags_created", tagsResult)

	// Add replaces the value of an existing key and appends new keys.
	addResult, err := client.AddTagsToResource(ctx, &rds.AddTagsToResourceInput{
		ResourceName: aws.String(arn),
		Tags: []types.Tag{
			{Key: aws.String("cost-center"), Value: aws.String("200")},
			{Key: aws.String("enabled"), Value: aws.String("true")},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_tags_add", addResult)

	tagsResult, err = client.ListTagsForResource(ctx, &rds.ListTagsForResourceInput{ResourceName: aws.String(arn)})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_tags_added", tagsResult)

	removeResult, err := client.RemoveTagsFromResource(ctx, &rds.RemoveTagsFromResourceInput{
		ResourceName: aws.String(arn),
		TagKeys:      []string{"Name", "enabled"},
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_tags_remove", removeResult)

	tagsResult, err = client.ListTagsForResource(ctx, &rds.ListTagsForResourceInput{ResourceName: aws.String(arn)})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_tags_removed", tagsResult)

	// Modify replaces the description and the subnets.
	modifyResult, err := client.ModifyDBSubnetGroup(ctx, &rds.ModifyDBSubnetGroupInput{
		DBSubnetGroupName:        aws.String(groupName),
		DBSubnetGroupDescription: aws.String("true"),
		SubnetIds:                subnetIDs[1:],
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields(rdsSubnetGroupIgnore...)).Assert(t.Name()+"_modify", modifyResult)

	// Describe without a name lists the group.
	listResult, err := client.DescribeDBSubnetGroups(ctx, &rds.DescribeDBSubnetGroupsInput{})
	if err != nil {
		t.Fatal(err)
	}

	found := false

	for _, group := range listResult.DBSubnetGroups {
		found = found || aws.ToString(group.DBSubnetGroupName) == groupName
	}

	if !found {
		t.Errorf("DescribeDBSubnetGroups did not list %s", groupName)
	}

	deleteResult, err := client.DeleteDBSubnetGroup(ctx, &rds.DeleteDBSubnetGroupInput{DBSubnetGroupName: aws.String(groupName)})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_delete", deleteResult)

	_, err = client.DescribeDBSubnetGroups(ctx, &rds.DescribeDBSubnetGroupsInput{DBSubnetGroupName: aws.String(groupName)})
	if err == nil {
		t.Fatal("expected error when describing deleted subnet group, got nil")
	}
	golden.New(t).Assert(t.Name()+"_describe_deleted", rdsErrorOf(t, err))

	_, err = client.ListTagsForResource(ctx, &rds.ListTagsForResourceInput{ResourceName: aws.String(arn)})
	if err == nil {
		t.Fatal("expected error when listing tags of deleted subnet group, got nil")
	}
	golden.New(t).Assert(t.Name()+"_tags_deleted", rdsErrorOf(t, err))
}

func TestRDS_DBSubnetGroupErrors(t *testing.T) {
	client := newRDSClient(t)
	ctx := t.Context()

	_, subnetIDs := createRDSTestNetwork(t, "10.62.0.0/16", "us-east-1a", "us-east-1b", "us-east-1a")
	_, otherSubnetIDs := createRDSTestNetwork(t, "10.63.0.0/16", "us-east-1b")
	groupName := "test-subnet-group-errors"

	deleteRDSSubnetGroupOnCleanup(t, client, groupName)

	_, err := client.CreateDBSubnetGroup(ctx, &rds.CreateDBSubnetGroupInput{
		DBSubnetGroupName:        aws.String(groupName),
		DBSubnetGroupDescription: aws.String("errors"),
		SubnetIds:                subnetIDs[:2],
	})
	if err != nil {
		t.Fatal(err)
	}

	create := func(name string, ids ...string) error {
		_, err := client.CreateDBSubnetGroup(ctx, &rds.CreateDBSubnetGroupInput{
			DBSubnetGroupName:        aws.String(name),
			DBSubnetGroupDescription: aws.String("errors"),
			SubnetIds:                ids,
		})

		return err
	}

	cases := []struct {
		name string
		err  error
	}{
		{name: "duplicate", err: create(groupName, subnetIDs[:2]...)},
		{name: "reserved_name", err: create("default", subnetIDs[:2]...)},
		{name: "single_az", err: create("test-subnet-group-single-az", subnetIDs[0], subnetIDs[2])},
		{name: "unknown_subnet", err: create("test-subnet-group-unknown", subnetIDs[0], "subnet-doesnotexist")},
	}

	errs := make(map[string]*rdsError, len(cases))

	for _, tc := range cases {
		if tc.err == nil {
			t.Fatalf("%s: expected an error, got nil", tc.name)
		}

		errs[tc.name] = rdsErrorOf(t, tc.err)
	}
	golden.New(t).Assert(t.Name()+"_create", errs)

	// The message names the VPC IDs, which differ per run.
	err = create("test-subnet-group-cross-vpc", subnetIDs[0], otherSubnetIDs[0])
	if err == nil {
		t.Fatal("expected error when mixing VPCs, got nil")
	}
	golden.New(t, golden.WithIgnoreFields("Message")).Assert(t.Name()+"_cross_vpc", rdsErrorOf(t, err))

	_, err = client.ModifyDBSubnetGroup(ctx, &rds.ModifyDBSubnetGroupInput{
		DBSubnetGroupName: aws.String("test-subnet-group-missing"),
		SubnetIds:         subnetIDs[:2],
	})
	if err == nil {
		t.Fatal("expected error when modifying a missing subnet group, got nil")
	}
	golden.New(t).Assert(t.Name()+"_modify_missing", rdsErrorOf(t, err))

	_, err = client.ModifyDBSubnetGroup(ctx, &rds.ModifyDBSubnetGroupInput{
		DBSubnetGroupName: aws.String(groupName),
		SubnetIds:         []string{subnetIDs[0]},
	})
	if err == nil {
		t.Fatal("expected error when modifying to a single AZ, got nil")
	}
	golden.New(t).Assert(t.Name()+"_modify_single_az", rdsErrorOf(t, err))

	_, err = client.DeleteDBSubnetGroup(ctx, &rds.DeleteDBSubnetGroupInput{DBSubnetGroupName: aws.String("test-subnet-group-missing")})
	if err == nil {
		t.Fatal("expected error when deleting a missing subnet group, got nil")
	}
	golden.New(t).Assert(t.Name()+"_delete_missing", rdsErrorOf(t, err))
}

func TestRDS_DBSubnetGroupInstanceLinkage(t *testing.T) {
	client := newRDSClient(t)
	ctx := t.Context()

	_, subnetIDs := createRDSTestNetwork(t, "10.64.0.0/16", "us-east-1a", "us-east-1b")
	groupName := "test-subnet-group-linkage"
	instanceID := "test-subnet-group-linkage-instance"

	deleteRDSSubnetGroupOnCleanup(t, client, groupName)

	_, err := client.CreateDBSubnetGroup(ctx, &rds.CreateDBSubnetGroupInput{
		DBSubnetGroupName:        aws.String(groupName),
		DBSubnetGroupDescription: aws.String("linkage"),
		SubnetIds:                subnetIDs,
	})
	if err != nil {
		t.Fatal(err)
	}

	instanceIgnore := []string{"DBInstanceArn", "DbiResourceId", "InstanceCreateTime", "Address", "VpcId", "SubnetIdentifier", "DBSubnetGroupArn", "ResultMetadata"}

	// An unknown group is rejected.
	_, err = client.CreateDBInstance(ctx, &rds.CreateDBInstanceInput{
		DBInstanceIdentifier: aws.String(instanceID),
		DBInstanceClass:      aws.String("db.t3.micro"),
		Engine:               aws.String("mysql"),
		DBSubnetGroupName:    aws.String("test-subnet-group-missing"),
	})
	if err == nil {
		t.Fatal("expected error when creating an instance in a missing subnet group, got nil")
	}
	golden.New(t).Assert(t.Name()+"_create_missing_group", rdsErrorOf(t, err))

	createResult, err := client.CreateDBInstance(ctx, &rds.CreateDBInstanceInput{
		DBInstanceIdentifier: aws.String(instanceID),
		DBInstanceClass:      aws.String("db.t3.micro"),
		Engine:               aws.String("mysql"),
		DBSubnetGroupName:    aws.String(groupName),
		Tags:                 []types.Tag{{Key: aws.String("build"), Value: aws.String("42")}},
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields(instanceIgnore...)).Assert(t.Name()+"_create", createResult)

	deleted := false

	t.Cleanup(func() {
		if !deleted {
			_, _ = client.DeleteDBInstance(context.Background(), &rds.DeleteDBInstanceInput{
				DBInstanceIdentifier: aws.String(instanceID),
				SkipFinalSnapshot:    aws.Bool(true),
			})
		}
	})

	descResult, err := client.DescribeDBInstances(ctx, &rds.DescribeDBInstancesInput{DBInstanceIdentifier: aws.String(instanceID)})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields(instanceIgnore...)).Assert(t.Name()+"_describe", descResult)

	// Tags on the instance are readable through its ARN.
	tagsResult, err := client.ListTagsForResource(ctx, &rds.ListTagsForResourceInput{ResourceName: createResult.DBInstance.DBInstanceArn})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_instance_tags", tagsResult)

	// The group cannot be deleted while the instance uses it.
	_, err = client.DeleteDBSubnetGroup(ctx, &rds.DeleteDBSubnetGroupInput{DBSubnetGroupName: aws.String(groupName)})
	if err == nil {
		t.Fatal("expected error when deleting a subnet group in use, got nil")
	}
	golden.New(t).Assert(t.Name()+"_delete_in_use", rdsErrorOf(t, err))

	_, err = client.DeleteDBInstance(ctx, &rds.DeleteDBInstanceInput{
		DBInstanceIdentifier: aws.String(instanceID),
		SkipFinalSnapshot:    aws.Bool(true),
	})
	if err != nil {
		t.Fatal(err)
	}

	deleted = true

	if _, err := client.DeleteDBSubnetGroup(ctx, &rds.DeleteDBSubnetGroupInput{DBSubnetGroupName: aws.String(groupName)}); err != nil {
		t.Fatalf("failed to delete the subnet group after its instance was deleted: %v", err)
	}
}

func TestRDS_ResourceTags(t *testing.T) {
	client := newRDSClient(t)
	ctx := t.Context()

	instanceID := "test-tags-db-instance"
	clusterID := "test-tags-db-cluster"
	snapshotID := "test-tags-db-snapshot"

	instance, err := client.CreateDBInstance(ctx, &rds.CreateDBInstanceInput{
		DBInstanceIdentifier: aws.String(instanceID),
		DBInstanceClass:      aws.String("db.t3.micro"),
		Engine:               aws.String("mysql"),
	})
	if err != nil {
		t.Fatal(err)
	}

	cluster, err := client.CreateDBCluster(ctx, &rds.CreateDBClusterInput{
		DBClusterIdentifier: aws.String(clusterID),
		Engine:              aws.String("aurora-mysql"),
		Tags:                []types.Tag{{Key: aws.String("tier"), Value: aws.String("1")}},
	})
	if err != nil {
		t.Fatal(err)
	}

	snapshot, err := client.CreateDBSnapshot(ctx, &rds.CreateDBSnapshotInput{
		DBSnapshotIdentifier: aws.String(snapshotID),
		DBInstanceIdentifier: aws.String(instanceID),
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteDBSnapshot(context.Background(), &rds.DeleteDBSnapshotInput{DBSnapshotIdentifier: aws.String(snapshotID)})
		_, _ = client.DeleteDBCluster(context.Background(), &rds.DeleteDBClusterInput{DBClusterIdentifier: aws.String(clusterID), SkipFinalSnapshot: aws.Bool(true)})
		_, _ = client.DeleteDBInstance(context.Background(), &rds.DeleteDBInstanceInput{DBInstanceIdentifier: aws.String(instanceID), SkipFinalSnapshot: aws.Bool(true)})
	})

	resources := []struct {
		name string
		arn  string
	}{
		{name: "instance", arn: aws.ToString(instance.DBInstance.DBInstanceArn)},
		{name: "cluster", arn: aws.ToString(cluster.DBCluster.DBClusterArn)},
		{name: "snapshot", arn: aws.ToString(snapshot.DBSnapshot.DBSnapshotArn)},
	}

	for _, res := range resources {
		if _, err := client.AddTagsToResource(ctx, &rds.AddTagsToResourceInput{
			ResourceName: aws.String(res.arn),
			Tags:         []types.Tag{{Key: aws.String("owner"), Value: aws.String("1000")}},
		}); err != nil {
			t.Fatal(err)
		}

		listResult, err := client.ListTagsForResource(ctx, &rds.ListTagsForResourceInput{ResourceName: aws.String(res.arn)})
		if err != nil {
			t.Fatal(err)
		}
		golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_"+res.name+"_list", listResult)

		if _, err := client.RemoveTagsFromResource(ctx, &rds.RemoveTagsFromResourceInput{
			ResourceName: aws.String(res.arn),
			TagKeys:      []string{"owner"},
		}); err != nil {
			t.Fatal(err)
		}

		listResult, err = client.ListTagsForResource(ctx, &rds.ListTagsForResourceInput{ResourceName: aws.String(res.arn)})
		if err != nil {
			t.Fatal(err)
		}
		golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_"+res.name+"_removed", listResult)
	}

	missing := []struct {
		name string
		arn  string
	}{
		{name: "instance", arn: "arn:aws:rds:us-east-1:000000000000:db:test-tags-missing"},
		{name: "cluster", arn: "arn:aws:rds:us-east-1:000000000000:cluster:test-tags-missing"},
		{name: "snapshot", arn: "arn:aws:rds:us-east-1:000000000000:snapshot:test-tags-missing"},
		{name: "subnet_group", arn: "arn:aws:rds:us-east-1:000000000000:subgrp:test-tags-missing"},
		{name: "param_group", arn: "arn:aws:rds:us-east-1:000000000000:pg:test-tags-missing"},
		// The ARN of another service or region does not name the instance here.
		{name: "other_service", arn: "arn:aws:sqs:us-east-1:000000000000:db:" + instanceID},
		{name: "other_region", arn: "arn:aws:rds:eu-west-1:000000000000:db:" + instanceID},
	}

	for _, res := range missing {
		_, err := client.ListTagsForResource(ctx, &rds.ListTagsForResourceInput{ResourceName: aws.String(res.arn)})
		if err == nil {
			t.Fatalf("%s: expected an error, got nil", res.name)
		}
		golden.New(t).Assert(t.Name()+"_missing_"+res.name, rdsErrorOf(t, err))
	}
}

func TestRDS_ErrorCodes(t *testing.T) {
	client := newRDSClient(t)
	ctx := t.Context()

	instanceID := "test-error-codes-instance"
	clusterID := "test-error-codes-cluster"
	snapshotID := "test-error-codes-snapshot"

	t.Cleanup(func() {
		_, _ = client.DeleteDBSnapshot(context.Background(), &rds.DeleteDBSnapshotInput{DBSnapshotIdentifier: aws.String(snapshotID)})
		_, _ = client.DeleteDBCluster(context.Background(), &rds.DeleteDBClusterInput{DBClusterIdentifier: aws.String(clusterID), SkipFinalSnapshot: aws.Bool(true)})
		_, _ = client.DeleteDBInstance(context.Background(), &rds.DeleteDBInstanceInput{DBInstanceIdentifier: aws.String(instanceID), SkipFinalSnapshot: aws.Bool(true)})
	})

	createInstance := func() error {
		_, err := client.CreateDBInstance(ctx, &rds.CreateDBInstanceInput{
			DBInstanceIdentifier: aws.String(instanceID),
			DBInstanceClass:      aws.String("db.t3.micro"),
			Engine:               aws.String("mysql"),
		})

		return err
	}
	createCluster := func() error {
		_, err := client.CreateDBCluster(ctx, &rds.CreateDBClusterInput{
			DBClusterIdentifier: aws.String(clusterID),
			Engine:              aws.String("aurora-mysql"),
		})

		return err
	}
	createSnapshot := func() error {
		_, err := client.CreateDBSnapshot(ctx, &rds.CreateDBSnapshotInput{
			DBSnapshotIdentifier: aws.String(snapshotID),
			DBInstanceIdentifier: aws.String(instanceID),
		})

		return err
	}

	_, missingInstanceErr := client.DescribeDBInstances(ctx, &rds.DescribeDBInstancesInput{DBInstanceIdentifier: aws.String(instanceID)})
	if missingInstanceErr == nil {
		t.Fatal("expected error when describing a missing instance, got nil")
	}

	// The SDK deserializes into the typed fault by wire code, which is what
	// callers such as Terraform match on.
	var notFound *types.DBInstanceNotFoundFault
	if !errors.As(missingInstanceErr, &notFound) {
		t.Errorf("expected *types.DBInstanceNotFoundFault, got %T: %v", missingInstanceErr, missingInstanceErr)
	}

	if err := createInstance(); err != nil {
		t.Fatalf("failed to create instance: %v", err)
	}

	if err := createCluster(); err != nil {
		t.Fatalf("failed to create cluster: %v", err)
	}

	if err := createSnapshot(); err != nil {
		t.Fatalf("failed to create snapshot: %v", err)
	}

	_, notStoppedErr := client.StartDBInstance(ctx, &rds.StartDBInstanceInput{DBInstanceIdentifier: aws.String(instanceID)})
	_, missingSnapshotErr := client.DeleteDBSnapshot(ctx, &rds.DeleteDBSnapshotInput{DBSnapshotIdentifier: aws.String("test-error-codes-missing-snapshot")})
	_, missingClusterErr := client.DescribeDBClusters(ctx, &rds.DescribeDBClustersInput{DBClusterIdentifier: aws.String("test-error-codes-missing-cluster")})

	cases := []struct {
		name string
		err  error
	}{
		{name: "instance_missing", err: missingInstanceErr},
		{name: "instance_duplicate", err: createInstance()},
		{name: "instance_not_stopped", err: notStoppedErr},
		{name: "cluster_missing", err: missingClusterErr},
		{name: "cluster_duplicate", err: createCluster()},
		{name: "snapshot_missing", err: missingSnapshotErr},
		{name: "snapshot_duplicate", err: createSnapshot()},
	}

	errs := make(map[string]*rdsError, len(cases))

	for _, tc := range cases {
		if tc.err == nil {
			t.Fatalf("%s: expected an error, got nil", tc.name)
		}

		errs[tc.name] = rdsErrorOf(t, tc.err)
	}
	golden.New(t).Assert(t.Name(), errs)
}

var (
	rdsInstanceIgnore = []string{"DBInstanceArn", "DbiResourceId", "InstanceCreateTime", "Address", "VpcId", "SubnetIdentifier", "DBSubnetGroupArn", "ResultMetadata"}
	rdsClusterIgnore  = []string{"DBClusterArn", "DbClusterResourceId", "ClusterCreateTime", "Endpoint", "ReaderEndpoint", "ResultMetadata"}
)

func createRDSSubnetGroup(t *testing.T, client *rds.Client, name string, subnetIDs []string) {
	t.Helper()

	_, err := client.CreateDBSubnetGroup(t.Context(), &rds.CreateDBSubnetGroupInput{
		DBSubnetGroupName:        aws.String(name),
		DBSubnetGroupDescription: aws.String(name),
		SubnetIds:                subnetIDs,
	})
	if err != nil {
		t.Fatalf("failed to create subnet group %s: %v", name, err)
	}

	deleteRDSSubnetGroupOnCleanup(t, client, name)
}

func TestRDS_DBClusterSubnetGroup(t *testing.T) {
	client := newRDSClient(t)
	ctx := t.Context()

	_, subnetIDs := createRDSTestNetwork(t, "10.65.0.0/16", "us-east-1a", "us-east-1b")
	groupName := "test-cluster-subnet-group"
	clusterID := "test-cluster-subnet-group-cluster"

	createRDSSubnetGroup(t, client, groupName, subnetIDs)

	// An unknown group is rejected.
	_, err := client.CreateDBCluster(ctx, &rds.CreateDBClusterInput{
		DBClusterIdentifier: aws.String(clusterID),
		Engine:              aws.String("aurora-mysql"),
		DBSubnetGroupName:   aws.String("test-subnet-group-missing"),
	})
	if err == nil {
		t.Fatal("expected error when creating a cluster in a missing subnet group, got nil")
	}
	golden.New(t).Assert(t.Name()+"_create_missing_group", rdsErrorOf(t, err))

	createResult, err := client.CreateDBCluster(ctx, &rds.CreateDBClusterInput{
		DBClusterIdentifier: aws.String(clusterID),
		Engine:              aws.String("aurora-mysql"),
		DBSubnetGroupName:   aws.String(groupName),
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields(rdsClusterIgnore...)).Assert(t.Name()+"_create", createResult)

	deleted := false

	t.Cleanup(func() {
		if !deleted {
			_, _ = client.DeleteDBCluster(context.Background(), &rds.DeleteDBClusterInput{
				DBClusterIdentifier: aws.String(clusterID),
				SkipFinalSnapshot:   aws.Bool(true),
			})
		}
	})

	descResult, err := client.DescribeDBClusters(ctx, &rds.DescribeDBClustersInput{DBClusterIdentifier: aws.String(clusterID)})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields(rdsClusterIgnore...)).Assert(t.Name()+"_describe", descResult)

	// A member reports the network of its cluster.
	const memberID, securityGroupID = "test-cluster-subnet-group-member", "sg-0123456789abcdef0"

	if _, err := client.ModifyDBCluster(ctx, &rds.ModifyDBClusterInput{
		DBClusterIdentifier: aws.String(clusterID), VpcSecurityGroupIds: []string{securityGroupID}, ApplyImmediately: aws.Bool(true),
	}); err != nil {
		t.Fatal(err)
	}

	member, err := client.CreateDBInstance(ctx, &rds.CreateDBInstanceInput{
		DBInstanceIdentifier: aws.String(memberID), DBInstanceClass: aws.String("db.r5.large"),
		Engine: aws.String("aurora-mysql"), DBClusterIdentifier: aws.String(clusterID),
	})
	if err != nil {
		t.Fatal(err)
	}

	if group := member.DBInstance.DBSubnetGroup; group == nil || aws.ToString(group.DBSubnetGroupName) != groupName {
		t.Errorf("member subnet group = %+v, want %s", group, groupName)
	}

	if groups := member.DBInstance.VpcSecurityGroups; len(groups) != 1 || aws.ToString(groups[0].VpcSecurityGroupId) != securityGroupID {
		t.Errorf("member security groups = %+v, want %s", groups, securityGroupID)
	}

	if _, err := client.DeleteDBInstance(ctx, &rds.DeleteDBInstanceInput{DBInstanceIdentifier: aws.String(memberID), SkipFinalSnapshot: aws.Bool(true)}); err != nil {
		t.Fatal(err)
	}

	// The group cannot be deleted while the cluster uses it.
	_, err = client.DeleteDBSubnetGroup(ctx, &rds.DeleteDBSubnetGroupInput{DBSubnetGroupName: aws.String(groupName)})
	if err == nil {
		t.Fatal("expected error when deleting a subnet group in use by a cluster, got nil")
	}
	golden.New(t).Assert(t.Name()+"_delete_in_use", rdsErrorOf(t, err))

	_, err = client.DeleteDBCluster(ctx, &rds.DeleteDBClusterInput{
		DBClusterIdentifier: aws.String(clusterID),
		SkipFinalSnapshot:   aws.Bool(true),
	})
	if err != nil {
		t.Fatal(err)
	}

	deleted = true

	if _, err := client.DeleteDBSubnetGroup(ctx, &rds.DeleteDBSubnetGroupInput{DBSubnetGroupName: aws.String(groupName)}); err != nil {
		t.Fatalf("failed to delete the subnet group after its cluster was deleted: %v", err)
	}
}

func TestRDS_ModifyDBInstanceSubnetGroup(t *testing.T) {
	client := newRDSClient(t)
	ctx := t.Context()

	_, subnetIDs := createRDSTestNetwork(t, "10.66.0.0/16", "us-east-1a", "us-east-1b")
	groupName := "test-modify-subnet-group-a"
	otherGroupName := "test-modify-subnet-group-b"
	instanceID := "test-modify-subnet-group-instance"

	createRDSSubnetGroup(t, client, groupName, subnetIDs)
	createRDSSubnetGroup(t, client, otherGroupName, subnetIDs[:2])

	_, err := client.CreateDBInstance(ctx, &rds.CreateDBInstanceInput{
		DBInstanceIdentifier: aws.String(instanceID),
		DBInstanceClass:      aws.String("db.t3.micro"),
		Engine:               aws.String("mysql"),
		DBSubnetGroupName:    aws.String(groupName),
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteDBInstance(context.Background(), &rds.DeleteDBInstanceInput{
			DBInstanceIdentifier: aws.String(instanceID),
			SkipFinalSnapshot:    aws.Bool(true),
		})
	})

	// An unknown group is rejected and leaves the instance unchanged.
	_, err = client.ModifyDBInstance(ctx, &rds.ModifyDBInstanceInput{
		DBInstanceIdentifier: aws.String(instanceID),
		DBSubnetGroupName:    aws.String("test-subnet-group-missing"),
		ApplyImmediately:     aws.Bool(true),
	})
	if err == nil {
		t.Fatal("expected error when moving an instance to a missing subnet group, got nil")
	}
	golden.New(t).Assert(t.Name()+"_missing_group", rdsErrorOf(t, err))

	modifyResult, err := client.ModifyDBInstance(ctx, &rds.ModifyDBInstanceInput{
		DBInstanceIdentifier: aws.String(instanceID),
		DBSubnetGroupName:    aws.String(otherGroupName),
		ApplyImmediately:     aws.Bool(true),
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields(rdsInstanceIgnore...)).Assert(t.Name()+"_modify", modifyResult)

	descResult, err := client.DescribeDBInstances(ctx, &rds.DescribeDBInstancesInput{DBInstanceIdentifier: aws.String(instanceID)})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields(rdsInstanceIgnore...)).Assert(t.Name()+"_describe", descResult)

	// The previous group is free again, the new one is in use.
	if _, err := client.DeleteDBSubnetGroup(ctx, &rds.DeleteDBSubnetGroupInput{DBSubnetGroupName: aws.String(groupName)}); err != nil {
		t.Fatalf("failed to delete the subnet group the instance moved away from: %v", err)
	}

	_, err = client.DeleteDBSubnetGroup(ctx, &rds.DeleteDBSubnetGroupInput{DBSubnetGroupName: aws.String(otherGroupName)})
	if err == nil {
		t.Fatal("expected error when deleting the subnet group the instance moved to, got nil")
	}
	golden.New(t).Assert(t.Name()+"_delete_in_use", rdsErrorOf(t, err))
}

func TestRDS_TagListOnDescribe(t *testing.T) {
	client := newRDSClient(t)
	ctx := t.Context()

	instanceID := "test-taglist-db-instance"
	clusterID := "test-taglist-db-cluster"
	snapshotID := "test-taglist-db-snapshot"

	t.Cleanup(func() {
		_, _ = client.DeleteDBSnapshot(context.Background(), &rds.DeleteDBSnapshotInput{DBSnapshotIdentifier: aws.String(snapshotID)})
		_, _ = client.DeleteDBCluster(context.Background(), &rds.DeleteDBClusterInput{DBClusterIdentifier: aws.String(clusterID), SkipFinalSnapshot: aws.Bool(true)})
		_, _ = client.DeleteDBInstance(context.Background(), &rds.DeleteDBInstanceInput{DBInstanceIdentifier: aws.String(instanceID), SkipFinalSnapshot: aws.Bool(true)})
	})

	// A key given twice is one tag, which has the value given last.
	instance, err := client.CreateDBInstance(ctx, &rds.CreateDBInstanceInput{
		DBInstanceIdentifier: aws.String(instanceID),
		DBInstanceClass:      aws.String("db.t3.micro"),
		Engine:               aws.String("mysql"),
		Tags: []types.Tag{
			{Key: aws.String("env"), Value: aws.String("overwritten")},
			{Key: aws.String("build"), Value: aws.String("42")},
			{Key: aws.String("env"), Value: aws.String("test")},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields(rdsInstanceIgnore...)).Assert(t.Name()+"_instance_create", instance)

	cluster, err := client.CreateDBCluster(ctx, &rds.CreateDBClusterInput{
		DBClusterIdentifier: aws.String(clusterID),
		Engine:              aws.String("aurora-mysql"),
		Tags:                []types.Tag{{Key: aws.String("tier"), Value: aws.String("0")}, {Key: aws.String("tier"), Value: aws.String("1")}},
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields(rdsClusterIgnore...)).Assert(t.Name()+"_cluster_create", cluster)

	snapshot, err := client.CreateDBSnapshot(ctx, &rds.CreateDBSnapshotInput{
		DBSnapshotIdentifier: aws.String(snapshotID),
		DBInstanceIdentifier: aws.String(instanceID),
		Tags:                 []types.Tag{{Key: aws.String("kind"), Value: aws.String("auto")}, {Key: aws.String("kind"), Value: aws.String("manual")}},
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("DBSnapshotArn", "DbiResourceId", "SnapshotCreateTime", "ResultMetadata")).Assert(t.Name()+"_snapshot_create", snapshot)

	// Tags changed through the tagging API show up on Describe.
	if _, err := client.AddTagsToResource(ctx, &rds.AddTagsToResourceInput{
		ResourceName: instance.DBInstance.DBInstanceArn,
		Tags:         []types.Tag{{Key: aws.String("build"), Value: aws.String("43")}, {Key: aws.String("owner"), Value: aws.String("team")}},
	}); err != nil {
		t.Fatal(err)
	}

	if _, err := client.AddTagsToResource(ctx, &rds.AddTagsToResourceInput{
		ResourceName: cluster.DBCluster.DBClusterArn,
		Tags:         []types.Tag{{Key: aws.String("owner"), Value: aws.String("team")}},
	}); err != nil {
		t.Fatal(err)
	}

	if _, err := client.RemoveTagsFromResource(ctx, &rds.RemoveTagsFromResourceInput{
		ResourceName: instance.DBInstance.DBInstanceArn,
		TagKeys:      []string{"env"},
	}); err != nil {
		t.Fatal(err)
	}

	instances, err := client.DescribeDBInstances(ctx, &rds.DescribeDBInstancesInput{DBInstanceIdentifier: aws.String(instanceID)})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields(rdsInstanceIgnore...)).Assert(t.Name()+"_instance_describe", instances)

	clusters, err := client.DescribeDBClusters(ctx, &rds.DescribeDBClustersInput{DBClusterIdentifier: aws.String(clusterID)})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields(rdsClusterIgnore...)).Assert(t.Name()+"_cluster_describe", clusters)

	deleted, err := client.DeleteDBSnapshot(ctx, &rds.DeleteDBSnapshotInput{DBSnapshotIdentifier: aws.String(snapshotID)})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("DBSnapshotArn", "DbiResourceId", "SnapshotCreateTime", "ResultMetadata")).Assert(t.Name()+"_snapshot_delete", deleted)
}

func TestRDS_DescribeDBSubnetGroupsPaging(t *testing.T) {
	client := newRDSClient(t)
	ctx := t.Context()

	const (
		prefix   = "test-paging-group-"
		total    = 25
		pageSize = 20
	)

	_, subnetIDs := createRDSTestNetwork(t, "10.67.0.0/16", "us-east-1a", "us-east-1b")

	// Created out of order to show that pages follow name order.
	for _, i := range []int{24, 3, 17, 0, 11, 22, 8, 5, 19, 1, 14, 9, 23, 6, 2, 21, 12, 7, 18, 4, 15, 10, 20, 13, 16} {
		createRDSSubnetGroup(t, client, fmt.Sprintf("%s%02d", prefix, i), subnetIDs)
	}

	var (
		names  []string
		marker *string
		pages  int
	)

	for {
		out, err := client.DescribeDBSubnetGroups(ctx, &rds.DescribeDBSubnetGroupsInput{
			MaxRecords: aws.Int32(pageSize),
			Marker:     marker,
		})
		if err != nil {
			t.Fatal(err)
		}

		pages++

		if len(out.DBSubnetGroups) > pageSize {
			t.Fatalf("page %d has %d groups, want at most %d", pages, len(out.DBSubnetGroups), pageSize)
		}

		if pages == 1 && (len(out.DBSubnetGroups) != pageSize || out.Marker == nil) {
			t.Fatalf("first page has %d groups and marker %v, want %d groups and a marker", len(out.DBSubnetGroups), out.Marker, pageSize)
		}

		for _, group := range out.DBSubnetGroups {
			if name := aws.ToString(group.DBSubnetGroupName); strings.HasPrefix(name, prefix) {
				names = append(names, name)
			}
		}

		if out.Marker == nil {
			break
		}

		marker = out.Marker
	}

	if pages < 2 {
		t.Errorf("walked %d pages, want at least 2", pages)
	}
	golden.New(t).Assert(t.Name()+"_names", names)

	// MaxRecords must be between 20 and 100.
	errs := make(map[string]*rdsError)

	for name, maxRecords := range map[string]int32{"below_minimum": 19, "above_maximum": 101, "zero": 0} {
		_, err := client.DescribeDBSubnetGroups(ctx, &rds.DescribeDBSubnetGroupsInput{MaxRecords: aws.Int32(maxRecords)})
		if err == nil {
			t.Fatalf("%s: expected an error, got nil", name)
		}

		errs[name] = rdsErrorOf(t, err)
	}

	_, err := client.DescribeDBSubnetGroups(ctx, &rds.DescribeDBSubnetGroupsInput{Marker: aws.String("not a marker!")})
	if err == nil {
		t.Fatal("invalid_marker: expected an error, got nil")
	}

	errs["invalid_marker"] = rdsErrorOf(t, err)

	golden.New(t).Assert(t.Name()+"_errors", errs)

	// The documented limits are accepted.
	for _, maxRecords := range []int32{20, 100} {
		if _, err := client.DescribeDBSubnetGroups(ctx, &rds.DescribeDBSubnetGroupsInput{MaxRecords: aws.Int32(maxRecords)}); err != nil {
			t.Errorf("MaxRecords %d: unexpected error: %v", maxRecords, err)
		}
	}
}

func TestRDS_DBSubnetGroupName(t *testing.T) {
	client := newRDSClient(t)
	ctx := t.Context()

	_, subnetIDs := createRDSTestNetwork(t, "10.68.0.0/16", "us-east-1a", "us-east-1b")
	givenName := "Test Subnet_Group.Mixed-Case"
	storedName := "test subnet_group.mixed-case"

	deleteRDSSubnetGroupOnCleanup(t, client, storedName)

	createResult, err := client.CreateDBSubnetGroup(ctx, &rds.CreateDBSubnetGroupInput{
		DBSubnetGroupName:        aws.String(givenName),
		DBSubnetGroupDescription: aws.String("mixed case"),
		SubnetIds:                subnetIDs,
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields(rdsSubnetGroupIgnore...)).Assert(t.Name()+"_create", createResult)

	// Lookups are case insensitive because the name is stored lowercase.
	descResult, err := client.DescribeDBSubnetGroups(ctx, &rds.DescribeDBSubnetGroupsInput{DBSubnetGroupName: aws.String(givenName)})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields(rdsSubnetGroupIgnore...)).Assert(t.Name()+"_describe", descResult)

	// The same name in another case is a duplicate.
	_, err = client.CreateDBSubnetGroup(ctx, &rds.CreateDBSubnetGroupInput{
		DBSubnetGroupName:        aws.String(storedName),
		DBSubnetGroupDescription: aws.String("duplicate"),
		SubnetIds:                subnetIDs,
	})
	if err == nil {
		t.Fatal("expected error when creating a duplicate in another case, got nil")
	}
	golden.New(t).Assert(t.Name()+"_duplicate", rdsErrorOf(t, err))

	invalid := map[string]string{
		"starts_with_digit":  "1-subnet-group",
		"starts_with_hyphen": "-subnet-group",
		"disallowed_char":    "subnet!group",
		"too_long":           "g" + strings.Repeat("0", 255),
		"reserved_upper":     "DEFAULT",
	}

	errs := make(map[string]*rdsError, len(invalid))

	for name, groupName := range invalid {
		_, err := client.CreateDBSubnetGroup(ctx, &rds.CreateDBSubnetGroupInput{
			DBSubnetGroupName:        aws.String(groupName),
			DBSubnetGroupDescription: aws.String("invalid"),
			SubnetIds:                subnetIDs,
		})
		if err == nil {
			t.Fatalf("%s: expected an error, got nil", name)
		}

		errs[name] = rdsErrorOf(t, err)
	}
	golden.New(t).Assert(t.Name()+"_invalid", errs)

	// The longest valid name is accepted.
	longest := "g" + strings.Repeat("0", 254)
	deleteRDSSubnetGroupOnCleanup(t, client, longest)

	if _, err := client.CreateDBSubnetGroup(ctx, &rds.CreateDBSubnetGroupInput{
		DBSubnetGroupName:        aws.String(longest),
		DBSubnetGroupDescription: aws.String("longest"),
		SubnetIds:                subnetIDs,
	}); err != nil {
		t.Errorf("a 255 character name was rejected: %v", err)
	}
}

// rdsParameterGroupIgnore lists the dynamic fields of DB parameter group responses.
var rdsParameterGroupIgnore = []string{"DBParameterGroupArn", "ResultMetadata"}

func deleteRDSParameterGroupOnCleanup(t *testing.T, client *rds.Client, name string) {
	t.Helper()

	t.Cleanup(func() {
		_, _ = client.DeleteDBParameterGroup(context.Background(), &rds.DeleteDBParameterGroupInput{DBParameterGroupName: aws.String(name)})
	})
}

func createRDSParameterGroup(t *testing.T, client *rds.Client, name string) {
	t.Helper()

	_, err := client.CreateDBParameterGroup(t.Context(), &rds.CreateDBParameterGroupInput{
		DBParameterGroupName:   aws.String(name),
		DBParameterGroupFamily: aws.String("mysql8.0"),
		Description:            aws.String(name),
	})
	if err != nil {
		t.Fatalf("failed to create parameter group %s: %v", name, err)
	}

	deleteRDSParameterGroupOnCleanup(t, client, name)
}

func rdsParameter(name, value string, method types.ApplyMethod) types.Parameter {
	return types.Parameter{ParameterName: aws.String(name), ParameterValue: aws.String(value), ApplyMethod: method}
}

func TestRDS_DBParameterGroupLifecycle(t *testing.T) {
	client := newRDSClient(t)
	ctx := t.Context()

	groupName := "test-pg-lifecycle"

	deleteRDSParameterGroupOnCleanup(t, client, groupName)

	createResult, err := client.CreateDBParameterGroup(ctx, &rds.CreateDBParameterGroupInput{
		DBParameterGroupName:   aws.String(groupName),
		DBParameterGroupFamily: aws.String("mysql8.0"),
		Description:            aws.String("lifecycle"),
		Tags:                   []types.Tag{{Key: aws.String("build"), Value: aws.String("42")}},
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields(rdsParameterGroupIgnore...)).Assert(t.Name()+"_create", createResult)

	descResult, err := client.DescribeDBParameterGroups(ctx, &rds.DescribeDBParameterGroupsInput{DBParameterGroupName: aws.String(groupName)})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields(rdsParameterGroupIgnore...)).Assert(t.Name()+"_describe", descResult)

	// A new group holds no user parameters.
	paramsResult, err := client.DescribeDBParameters(ctx, &rds.DescribeDBParametersInput{
		DBParameterGroupName: aws.String(groupName),
		Source:               aws.String("user"),
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_parameters_empty", paramsResult)

	// Numeric values and both apply methods are returned as sent.
	modifyResult, err := client.ModifyDBParameterGroup(ctx, &rds.ModifyDBParameterGroupInput{
		DBParameterGroupName: aws.String(groupName),
		Parameters: []types.Parameter{
			rdsParameter("max_connections", "100", types.ApplyMethodPendingReboot),
			rdsParameter("slow_query_log", "1", types.ApplyMethodImmediate),
			rdsParameter("long_query_time", "0.5", types.ApplyMethodImmediate),
			rdsParameter("general_log", "ON", types.ApplyMethodImmediate),
			rdsParameter("sql_mode", "", types.ApplyMethodImmediate),
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_modify", modifyResult)

	paramsResult, err = client.DescribeDBParameters(ctx, &rds.DescribeDBParametersInput{
		DBParameterGroupName: aws.String(groupName),
		Source:               aws.String("user"),
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_parameters", paramsResult)

	// Modifying a parameter again replaces its value and apply method.
	if _, err := client.ModifyDBParameterGroup(ctx, &rds.ModifyDBParameterGroupInput{
		DBParameterGroupName: aws.String(groupName),
		Parameters:           []types.Parameter{rdsParameter("max_connections", "200", types.ApplyMethodImmediate)},
	}); err != nil {
		t.Fatal(err)
	}

	paramsResult, err = client.DescribeDBParameters(ctx, &rds.DescribeDBParametersInput{DBParameterGroupName: aws.String(groupName)})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_parameters_updated", paramsResult)

	// The system source holds nothing because kumo has no parameter catalog.
	systemResult, err := client.DescribeDBParameters(ctx, &rds.DescribeDBParametersInput{
		DBParameterGroupName: aws.String(groupName),
		Source:               aws.String("system"),
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_parameters_system", systemResult)

	// Reset removes only the listed parameters.
	resetResult, err := client.ResetDBParameterGroup(ctx, &rds.ResetDBParameterGroupInput{
		DBParameterGroupName: aws.String(groupName),
		Parameters: []types.Parameter{
			{ParameterName: aws.String("max_connections"), ApplyMethod: types.ApplyMethodImmediate},
			{ParameterName: aws.String("not_set"), ApplyMethod: types.ApplyMethodImmediate},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_reset", resetResult)

	paramsResult, err = client.DescribeDBParameters(ctx, &rds.DescribeDBParametersInput{DBParameterGroupName: aws.String(groupName)})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_parameters_reset", paramsResult)

	// ResetAllParameters removes the rest.
	resetAllResult, err := client.ResetDBParameterGroup(ctx, &rds.ResetDBParameterGroupInput{
		DBParameterGroupName: aws.String(groupName),
		ResetAllParameters:   aws.Bool(true),
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_reset_all", resetAllResult)

	paramsResult, err = client.DescribeDBParameters(ctx, &rds.DescribeDBParametersInput{DBParameterGroupName: aws.String(groupName)})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_parameters_reset_all", paramsResult)

	// A reset that neither lists parameters nor says to reset all resets all.
	if _, err := client.ModifyDBParameterGroup(ctx, &rds.ModifyDBParameterGroupInput{
		DBParameterGroupName: aws.String(groupName),
		Parameters:           []types.Parameter{rdsParameter("max_connections", "300", types.ApplyMethodImmediate)},
	}); err != nil {
		t.Fatal(err)
	}

	if _, err := client.ResetDBParameterGroup(ctx, &rds.ResetDBParameterGroupInput{DBParameterGroupName: aws.String(groupName)}); err != nil {
		t.Fatal(err)
	}

	paramsResult, err = client.DescribeDBParameters(ctx, &rds.DescribeDBParametersInput{DBParameterGroupName: aws.String(groupName)})
	if err != nil {
		t.Fatal(err)
	}

	if len(paramsResult.Parameters) != 0 {
		t.Errorf("%d parameters after a reset without a list, want none", len(paramsResult.Parameters))
	}

	if _, err := client.DeleteDBParameterGroup(ctx, &rds.DeleteDBParameterGroupInput{DBParameterGroupName: aws.String(groupName)}); err != nil {
		t.Fatal(err)
	}

	_, err = client.DescribeDBParameterGroups(ctx, &rds.DescribeDBParameterGroupsInput{DBParameterGroupName: aws.String(groupName)})
	if err == nil {
		t.Fatal("expected error when describing a deleted parameter group, got nil")
	}
	golden.New(t).Assert(t.Name()+"_describe_deleted", rdsErrorOf(t, err))
}

func TestRDS_DBParameterGroupTags(t *testing.T) {
	client := newRDSClient(t)
	ctx := t.Context()

	groupName := "test-pg-tags"

	deleteRDSParameterGroupOnCleanup(t, client, groupName)

	createResult, err := client.CreateDBParameterGroup(ctx, &rds.CreateDBParameterGroupInput{
		DBParameterGroupName:   aws.String(groupName),
		DBParameterGroupFamily: aws.String("postgres16"),
		Description:            aws.String("tags"),
		Tags:                   []types.Tag{{Key: aws.String("env"), Value: aws.String("dev")}},
	})
	if err != nil {
		t.Fatal(err)
	}

	arn := createResult.DBParameterGroup.DBParameterGroupArn

	created, err := client.ListTagsForResource(ctx, &rds.ListTagsForResourceInput{ResourceName: arn})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_created", created)

	if _, err := client.AddTagsToResource(ctx, &rds.AddTagsToResourceInput{
		ResourceName: arn,
		Tags: []types.Tag{
			{Key: aws.String("env"), Value: aws.String("prod")},
			{Key: aws.String("owner"), Value: aws.String("1000")},
		},
	}); err != nil {
		t.Fatal(err)
	}

	added, err := client.ListTagsForResource(ctx, &rds.ListTagsForResourceInput{ResourceName: arn})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_added", added)

	if _, err := client.RemoveTagsFromResource(ctx, &rds.RemoveTagsFromResourceInput{
		ResourceName: arn,
		TagKeys:      []string{"env"},
	}); err != nil {
		t.Fatal(err)
	}

	removed, err := client.ListTagsForResource(ctx, &rds.ListTagsForResourceInput{ResourceName: arn})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_removed", removed)
}

func TestRDS_DBParameterGroupErrors(t *testing.T) {
	client := newRDSClient(t)
	ctx := t.Context()

	groupName := "test-pg-errors"
	missingName := "test-pg-errors-missing"

	createRDSParameterGroup(t, client, groupName)

	errs := make(map[string]*rdsError)

	record := func(name string, err error) {
		t.Helper()

		if err == nil {
			t.Fatalf("%s: expected an error, got nil", name)
		}

		errs[name] = rdsErrorOf(t, err)
	}

	_, err := client.CreateDBParameterGroup(ctx, &rds.CreateDBParameterGroupInput{
		DBParameterGroupName:   aws.String(groupName),
		DBParameterGroupFamily: aws.String("mysql8.0"),
		Description:            aws.String("duplicate"),
	})
	record("create_duplicate", err)

	_, err = client.DescribeDBParameterGroups(ctx, &rds.DescribeDBParameterGroupsInput{DBParameterGroupName: aws.String(missingName)})
	record("describe_missing", err)

	_, err = client.ModifyDBParameterGroup(ctx, &rds.ModifyDBParameterGroupInput{
		DBParameterGroupName: aws.String(missingName),
		Parameters:           []types.Parameter{rdsParameter("max_connections", "1", types.ApplyMethodImmediate)},
	})
	record("modify_missing", err)

	_, err = client.ResetDBParameterGroup(ctx, &rds.ResetDBParameterGroupInput{
		DBParameterGroupName: aws.String(missingName),
		ResetAllParameters:   aws.Bool(true),
	})
	record("reset_missing", err)

	_, err = client.DeleteDBParameterGroup(ctx, &rds.DeleteDBParameterGroupInput{DBParameterGroupName: aws.String(missingName)})
	record("delete_missing", err)

	_, err = client.DescribeDBParameters(ctx, &rds.DescribeDBParametersInput{DBParameterGroupName: aws.String(missingName)})
	record("describe_parameters_missing", err)

	_, err = newRDSClientWithoutValidation(t).CreateDBParameterGroup(ctx, &rds.CreateDBParameterGroupInput{
		DBParameterGroupName:   aws.String(missingName),
		DBParameterGroupFamily: aws.String("mysql8.0"),
	})
	record("create_without_description", err)

	tooMany := make([]types.Parameter, 0, 21)
	for i := range 21 {
		tooMany = append(tooMany, rdsParameter(fmt.Sprintf("param_%02d", i), "1", types.ApplyMethodImmediate))
	}

	_, err = client.ModifyDBParameterGroup(ctx, &rds.ModifyDBParameterGroupInput{DBParameterGroupName: aws.String(groupName), Parameters: tooMany})
	record("modify_too_many", err)

	_, err = client.ResetDBParameterGroup(ctx, &rds.ResetDBParameterGroupInput{DBParameterGroupName: aws.String(groupName), Parameters: tooMany})
	record("reset_too_many", err)

	_, err = client.ModifyDBParameterGroup(ctx, &rds.ModifyDBParameterGroupInput{
		DBParameterGroupName: aws.String(groupName),
		Parameters:           []types.Parameter{rdsParameter("max_connections", "1", types.ApplyMethod("later"))},
	})
	record("modify_invalid_apply_method", err)

	for name, parameter := range map[string]types.Parameter{
		"modify_without_name":         {ParameterValue: aws.String("1"), ApplyMethod: types.ApplyMethodImmediate},
		"modify_without_value":        {ParameterName: aws.String("max_connections"), ApplyMethod: types.ApplyMethodImmediate},
		"modify_without_apply_method": {ParameterName: aws.String("max_connections"), ParameterValue: aws.String("1")},
	} {
		_, err = client.ModifyDBParameterGroup(ctx, &rds.ModifyDBParameterGroupInput{
			DBParameterGroupName: aws.String(groupName), Parameters: []types.Parameter{parameter},
		})
		record(name, err)
	}

	_, err = client.ResetDBParameterGroup(ctx, &rds.ResetDBParameterGroupInput{
		DBParameterGroupName: aws.String(groupName),
		Parameters:           []types.Parameter{{ApplyMethod: types.ApplyMethodImmediate}},
	})
	record("reset_without_name", err)

	// None of the failed requests changed the group.
	paramsResult, err := client.DescribeDBParameters(ctx, &rds.DescribeDBParametersInput{DBParameterGroupName: aws.String(groupName)})
	if err != nil {
		t.Fatal(err)
	}

	if len(paramsResult.Parameters) != 0 {
		t.Errorf("failed requests left %d parameters in the group", len(paramsResult.Parameters))
	}

	_, err = client.DescribeDBParameters(ctx, &rds.DescribeDBParametersInput{DBParameterGroupName: aws.String(groupName), Source: aws.String("bogus")})
	record("describe_parameters_invalid_source", err)

	// The default groups AWS owns cannot be changed.
	_, err = client.ModifyDBParameterGroup(ctx, &rds.ModifyDBParameterGroupInput{
		DBParameterGroupName: aws.String("default.mysql8.0"),
		Parameters:           []types.Parameter{rdsParameter("max_connections", "1", types.ApplyMethodImmediate)},
	})
	record("modify_default", err)

	_, err = client.ResetDBParameterGroup(ctx, &rds.ResetDBParameterGroupInput{DBParameterGroupName: aws.String("default.mysql8.0"), ResetAllParameters: aws.Bool(true)})
	record("reset_default", err)

	_, err = client.DeleteDBParameterGroup(ctx, &rds.DeleteDBParameterGroupInput{DBParameterGroupName: aws.String("default.mysql8.0")})
	record("delete_default", err)

	invalid := map[string]string{
		"create_default_name":       "default.mysql8.0",
		"create_starts_with_digit":  "1-group",
		"create_ends_with_hyphen":   "group-",
		"create_double_hyphen":      "my--group",
		"create_underscore":         "my_group",
		"create_too_long":           "g" + strings.Repeat("0", 255),
		"create_starts_with_hyphen": "-group",
		"create_disallowed_char":    "group!",
		"create_with_space":         "my group",
	}

	for name, invalidName := range invalid {
		_, err := client.CreateDBParameterGroup(ctx, &rds.CreateDBParameterGroupInput{
			DBParameterGroupName:   aws.String(invalidName),
			DBParameterGroupFamily: aws.String("mysql8.0"),
			Description:            aws.String("invalid"),
		})
		record(name, err)
	}

	golden.New(t).Assert(t.Name(), errs)

	// The longest valid name is accepted.
	longest := "g" + strings.Repeat("0", 254)
	deleteRDSParameterGroupOnCleanup(t, client, longest)

	if _, err := client.CreateDBParameterGroup(ctx, &rds.CreateDBParameterGroupInput{
		DBParameterGroupName:   aws.String(longest),
		DBParameterGroupFamily: aws.String("mysql8.0"),
		Description:            aws.String("longest"),
	}); err != nil {
		t.Errorf("a 255 character name was rejected: %v", err)
	}

	// Exactly 20 parameters are accepted.
	if _, err := client.ModifyDBParameterGroup(ctx, &rds.ModifyDBParameterGroupInput{DBParameterGroupName: aws.String(groupName), Parameters: tooMany[:20]}); err != nil {
		t.Errorf("20 parameters were rejected: %v", err)
	}
}

func TestRDS_DBParameterGroupName(t *testing.T) {
	client := newRDSClient(t)
	ctx := t.Context()

	givenName := "Test-PG-Mixed-Case"
	storedName := "test-pg-mixed-case"

	deleteRDSParameterGroupOnCleanup(t, client, storedName)

	createResult, err := client.CreateDBParameterGroup(ctx, &rds.CreateDBParameterGroupInput{
		DBParameterGroupName:   aws.String(givenName),
		DBParameterGroupFamily: aws.String("mysql8.0"),
		Description:            aws.String("mixed case"),
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields(rdsParameterGroupIgnore...)).Assert(t.Name()+"_create", createResult)

	// Lookups are case insensitive because the name is stored lowercase.
	descResult, err := client.DescribeDBParameterGroups(ctx, &rds.DescribeDBParameterGroupsInput{DBParameterGroupName: aws.String(givenName)})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields(rdsParameterGroupIgnore...)).Assert(t.Name()+"_describe", descResult)

	_, err = client.CreateDBParameterGroup(ctx, &rds.CreateDBParameterGroupInput{
		DBParameterGroupName:   aws.String(storedName),
		DBParameterGroupFamily: aws.String("mysql8.0"),
		Description:            aws.String("duplicate"),
	})
	if err == nil {
		t.Fatal("expected error when creating a duplicate in another case, got nil")
	}
	golden.New(t).Assert(t.Name()+"_duplicate", rdsErrorOf(t, err))

	modifyResult, err := client.ModifyDBParameterGroup(ctx, &rds.ModifyDBParameterGroupInput{
		DBParameterGroupName: aws.String(givenName),
		Parameters:           []types.Parameter{rdsParameter("max_connections", "10", types.ApplyMethodImmediate)},
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_modify", modifyResult)
}

func TestRDS_DBParameterGroupInstanceLinkage(t *testing.T) {
	client := newRDSClient(t)
	ctx := t.Context()

	groupName := "test-pg-linkage"
	otherGroupName := "test-pg-linkage-other"
	instanceID := "test-pg-linkage-instance"

	createRDSParameterGroup(t, client, groupName)
	createRDSParameterGroup(t, client, otherGroupName)

	// An unknown group is rejected.
	_, err := client.CreateDBInstance(ctx, &rds.CreateDBInstanceInput{
		DBInstanceIdentifier: aws.String(instanceID),
		DBInstanceClass:      aws.String("db.t3.micro"),
		Engine:               aws.String("mysql"),
		DBParameterGroupName: aws.String("test-pg-linkage-missing"),
	})
	if err == nil {
		t.Fatal("expected error when creating an instance with a missing parameter group, got nil")
	}
	golden.New(t).Assert(t.Name()+"_create_missing_group", rdsErrorOf(t, err))

	createResult, err := client.CreateDBInstance(ctx, &rds.CreateDBInstanceInput{
		DBInstanceIdentifier: aws.String(instanceID),
		DBInstanceClass:      aws.String("db.t3.micro"),
		Engine:               aws.String("mysql"),
		DBParameterGroupName: aws.String("Test-PG-Linkage"),
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields(rdsInstanceIgnore...)).Assert(t.Name()+"_create", createResult)

	deleted := false

	t.Cleanup(func() {
		if !deleted {
			_, _ = client.DeleteDBInstance(context.Background(), &rds.DeleteDBInstanceInput{
				DBInstanceIdentifier: aws.String(instanceID),
				SkipFinalSnapshot:    aws.Bool(true),
			})
		}
	})

	descResult, err := client.DescribeDBInstances(ctx, &rds.DescribeDBInstancesInput{DBInstanceIdentifier: aws.String(instanceID)})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields(rdsInstanceIgnore...)).Assert(t.Name()+"_describe", descResult)

	// The group cannot be deleted while the instance uses it.
	_, err = client.DeleteDBParameterGroup(ctx, &rds.DeleteDBParameterGroupInput{DBParameterGroupName: aws.String(groupName)})
	if err == nil {
		t.Fatal("expected error when deleting a parameter group in use, got nil")
	}
	golden.New(t).Assert(t.Name()+"_delete_in_use", rdsErrorOf(t, err))

	// An unknown group is rejected on modify.
	_, err = client.ModifyDBInstance(ctx, &rds.ModifyDBInstanceInput{
		DBInstanceIdentifier: aws.String(instanceID),
		DBParameterGroupName: aws.String("test-pg-linkage-missing"),
		ApplyImmediately:     aws.Bool(true),
	})
	if err == nil {
		t.Fatal("expected error when modifying an instance to a missing parameter group, got nil")
	}
	golden.New(t).Assert(t.Name()+"_modify_missing_group", rdsErrorOf(t, err))

	modifyResult, err := client.ModifyDBInstance(ctx, &rds.ModifyDBInstanceInput{
		DBInstanceIdentifier: aws.String(instanceID),
		DBParameterGroupName: aws.String(otherGroupName),
		ApplyImmediately:     aws.Bool(true),
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields(rdsInstanceIgnore...)).Assert(t.Name()+"_modify", modifyResult)

	// The first group is free again, the second is now in use.
	if _, err := client.DeleteDBParameterGroup(ctx, &rds.DeleteDBParameterGroupInput{DBParameterGroupName: aws.String(groupName)}); err != nil {
		t.Fatalf("failed to delete the parameter group the instance left: %v", err)
	}

	if _, err := client.DeleteDBParameterGroup(ctx, &rds.DeleteDBParameterGroupInput{DBParameterGroupName: aws.String(otherGroupName)}); err == nil {
		t.Fatal("expected error when deleting the parameter group the instance moved to, got nil")
	}

	if _, err := client.DeleteDBInstance(ctx, &rds.DeleteDBInstanceInput{
		DBInstanceIdentifier: aws.String(instanceID),
		SkipFinalSnapshot:    aws.Bool(true),
	}); err != nil {
		t.Fatal(err)
	}

	deleted = true

	if _, err := client.DeleteDBParameterGroup(ctx, &rds.DeleteDBParameterGroupInput{DBParameterGroupName: aws.String(otherGroupName)}); err != nil {
		t.Fatalf("failed to delete the parameter group after its instance was deleted: %v", err)
	}
}

func TestRDS_DescribeDBParameterGroupsPaging(t *testing.T) {
	client := newRDSClient(t)
	ctx := t.Context()

	const (
		prefix   = "test-pg-paging-"
		total    = 25
		pageSize = 20
	)

	// Created out of order to show that pages follow name order.
	for _, i := range []int{24, 3, 17, 0, 11, 22, 8, 5, 19, 1, 14, 9, 23, 6, 2, 21, 12, 7, 18, 4, 15, 10, 20, 13, 16} {
		createRDSParameterGroup(t, client, fmt.Sprintf("%s%02d", prefix, i))
	}

	var (
		names  []string
		marker *string
		pages  int
	)

	for {
		out, err := client.DescribeDBParameterGroups(ctx, &rds.DescribeDBParameterGroupsInput{
			MaxRecords: aws.Int32(pageSize),
			Marker:     marker,
		})
		if err != nil {
			t.Fatal(err)
		}

		pages++

		if len(out.DBParameterGroups) > pageSize {
			t.Fatalf("page %d has %d groups, want at most %d", pages, len(out.DBParameterGroups), pageSize)
		}

		if pages == 1 && (len(out.DBParameterGroups) != pageSize || out.Marker == nil) {
			t.Fatalf("first page has %d groups and marker %v, want %d groups and a marker", len(out.DBParameterGroups), out.Marker, pageSize)
		}

		for _, group := range out.DBParameterGroups {
			if name := aws.ToString(group.DBParameterGroupName); strings.HasPrefix(name, prefix) {
				names = append(names, name)
			}
		}

		if out.Marker == nil {
			break
		}

		marker = out.Marker
	}

	if pages < 2 {
		t.Errorf("walked %d pages, want at least 2", pages)
	}

	if len(names) != total {
		t.Errorf("walked %d groups, want %d", len(names), total)
	}
	golden.New(t).Assert(t.Name()+"_names", names)

	// MaxRecords must be between 20 and 100.
	errs := make(map[string]*rdsError)

	for name, maxRecords := range map[string]int32{"below_minimum": 19, "above_maximum": 101} {
		_, err := client.DescribeDBParameterGroups(ctx, &rds.DescribeDBParameterGroupsInput{MaxRecords: aws.Int32(maxRecords)})
		if err == nil {
			t.Fatalf("%s: expected an error, got nil", name)
		}

		errs[name] = rdsErrorOf(t, err)
	}

	_, err := client.DescribeDBParameterGroups(ctx, &rds.DescribeDBParameterGroupsInput{Marker: aws.String("not a marker!")})
	if err == nil {
		t.Fatal("invalid_marker: expected an error, got nil")
	}

	errs["invalid_marker"] = rdsErrorOf(t, err)

	golden.New(t).Assert(t.Name()+"_errors", errs)
}

func TestRDS_DescribeDBParametersPaging(t *testing.T) {
	client := newRDSClient(t)
	ctx := t.Context()

	const (
		total    = 25
		pageSize = 20
	)

	groupName := "test-pg-params-paging"

	createRDSParameterGroup(t, client, groupName)

	// A request takes at most 20 parameters, so the 25 are set in two.
	for _, batch := range [][2]int{{0, 13}, {13, total}} {
		params := make([]types.Parameter, 0, pageSize)

		// Set out of order to show that pages follow name order.
		for i := batch[1] - 1; i >= batch[0]; i-- {
			params = append(params, rdsParameter(fmt.Sprintf("param_%02d", i), fmt.Sprint(i), types.ApplyMethodImmediate))
		}

		if _, err := client.ModifyDBParameterGroup(ctx, &rds.ModifyDBParameterGroupInput{
			DBParameterGroupName: aws.String(groupName),
			Parameters:           params,
		}); err != nil {
			t.Fatal(err)
		}
	}

	var (
		names  []string
		marker *string
		pages  int
	)

	for {
		out, err := client.DescribeDBParameters(ctx, &rds.DescribeDBParametersInput{
			DBParameterGroupName: aws.String(groupName),
			Source:               aws.String("user"),
			MaxRecords:           aws.Int32(pageSize),
			Marker:               marker,
		})
		if err != nil {
			t.Fatal(err)
		}

		pages++

		if len(out.Parameters) > pageSize {
			t.Fatalf("page %d has %d parameters, want at most %d", pages, len(out.Parameters), pageSize)
		}

		for _, param := range out.Parameters {
			names = append(names, aws.ToString(param.ParameterName)+"="+aws.ToString(param.ParameterValue))
		}

		if out.Marker == nil {
			break
		}

		marker = out.Marker
	}

	if pages != 2 {
		t.Errorf("walked %d pages, want 2", pages)
	}
	golden.New(t).Assert(t.Name()+"_names", names)

	// MaxRecords must be between 20 and 100.
	errs := make(map[string]*rdsError)

	for name, maxRecords := range map[string]int32{"below_minimum": 19, "above_maximum": 101} {
		_, err := client.DescribeDBParameters(ctx, &rds.DescribeDBParametersInput{DBParameterGroupName: aws.String(groupName), MaxRecords: aws.Int32(maxRecords)})
		if err == nil {
			t.Fatalf("%s: expected an error, got nil", name)
		}

		errs[name] = rdsErrorOf(t, err)
	}

	_, err := client.DescribeDBParameters(ctx, &rds.DescribeDBParametersInput{DBParameterGroupName: aws.String(groupName), Marker: aws.String("not a marker!")})
	if err == nil {
		t.Fatal("invalid_marker: expected an error, got nil")
	}

	errs["invalid_marker"] = rdsErrorOf(t, err)

	golden.New(t).Assert(t.Name()+"_errors", errs)
}

// newRDSClientWithoutValidation returns a client that does not check required
// parameters before sending, so a request can reach the server without them.
func newRDSClientWithoutValidation(t *testing.T) *rds.Client {
	t.Helper()

	return rds.NewFromConfig(awsConfig(t), func(o *rds.Options) {
		o.BaseEndpoint = aws.String(testEndpoint())
		o.APIOptions = append(o.APIOptions, func(stack *middleware.Stack) error {
			if _, err := stack.Initialize.Remove("OperationInputValidation"); err != nil {
				return fmt.Errorf("remove input validation: %w", err)
			}

			return nil
		})
	})
}

func TestRDS_MissingParameter(t *testing.T) {
	client := newRDSClientWithoutValidation(t)
	ctx := t.Context()

	cases := []struct {
		name string
		call func() error
	}{
		{name: "create_instance_identifier", call: func() error {
			_, err := client.CreateDBInstance(ctx, &rds.CreateDBInstanceInput{
				DBInstanceClass: aws.String("db.t3.micro"),
				Engine:          aws.String("mysql"),
			})

			return err
		}},
		{name: "create_instance_class", call: func() error {
			_, err := client.CreateDBInstance(ctx, &rds.CreateDBInstanceInput{
				DBInstanceIdentifier: aws.String("test-missing-param-instance"),
				Engine:               aws.String("mysql"),
			})

			return err
		}},
		{name: "create_instance_engine", call: func() error {
			_, err := client.CreateDBInstance(ctx, &rds.CreateDBInstanceInput{
				DBInstanceIdentifier: aws.String("test-missing-param-instance"),
				DBInstanceClass:      aws.String("db.t3.micro"),
			})

			return err
		}},
		{name: "delete_instance", call: func() error {
			_, err := client.DeleteDBInstance(ctx, &rds.DeleteDBInstanceInput{})

			return err
		}},
		{name: "modify_instance", call: func() error {
			_, err := client.ModifyDBInstance(ctx, &rds.ModifyDBInstanceInput{})

			return err
		}},
		{name: "start_instance", call: func() error {
			_, err := client.StartDBInstance(ctx, &rds.StartDBInstanceInput{})

			return err
		}},
		{name: "stop_instance", call: func() error {
			_, err := client.StopDBInstance(ctx, &rds.StopDBInstanceInput{})

			return err
		}},
		{name: "create_cluster_identifier", call: func() error {
			_, err := client.CreateDBCluster(ctx, &rds.CreateDBClusterInput{Engine: aws.String("aurora-mysql")})

			return err
		}},
		{name: "create_cluster_engine", call: func() error {
			_, err := client.CreateDBCluster(ctx, &rds.CreateDBClusterInput{
				DBClusterIdentifier: aws.String("test-missing-param-cluster"),
			})

			return err
		}},
		{name: "delete_cluster", call: func() error {
			_, err := client.DeleteDBCluster(ctx, &rds.DeleteDBClusterInput{})

			return err
		}},
		{name: "modify_cluster", call: func() error {
			_, err := client.ModifyDBCluster(ctx, &rds.ModifyDBClusterInput{})

			return err
		}},
		{name: "create_snapshot_identifier", call: func() error {
			_, err := client.CreateDBSnapshot(ctx, &rds.CreateDBSnapshotInput{
				DBInstanceIdentifier: aws.String("test-missing-param-instance"),
			})

			return err
		}},
		{name: "create_snapshot_instance", call: func() error {
			_, err := client.CreateDBSnapshot(ctx, &rds.CreateDBSnapshotInput{
				DBSnapshotIdentifier: aws.String("test-missing-param-snapshot"),
			})

			return err
		}},
		{name: "delete_snapshot", call: func() error {
			_, err := client.DeleteDBSnapshot(ctx, &rds.DeleteDBSnapshotInput{})

			return err
		}},
		{name: "create_subnet_group_name", call: func() error {
			_, err := client.CreateDBSubnetGroup(ctx, &rds.CreateDBSubnetGroupInput{
				DBSubnetGroupDescription: aws.String("missing name"),
				SubnetIds:                []string{"subnet-00000000"},
			})

			return err
		}},
		{name: "delete_subnet_group", call: func() error {
			_, err := client.DeleteDBSubnetGroup(ctx, &rds.DeleteDBSubnetGroupInput{})

			return err
		}},
	}

	errs := make(map[string]*rdsError, len(cases))

	for _, tc := range cases {
		err := tc.call()
		if err == nil {
			t.Fatalf("%s: expected an error, got nil", tc.name)
		}

		errs[tc.name] = rdsErrorOf(t, err)
	}

	golden.New(t).Assert(t.Name(), errs)
}
