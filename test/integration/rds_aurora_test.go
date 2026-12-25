//go:build integration

package integration

import (
	"context"
	"fmt"
	"io"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/rds"
	"github.com/aws/aws-sdk-go-v2/service/rds/types"
	"github.com/aws/smithy-go/middleware"
	smithyhttp "github.com/aws/smithy-go/transport/http"
	"github.com/sivchari/golden"
)

var (
	auroraMemberIgnore   = []string{"DBClusterArn", "DbClusterResourceId", "ClusterCreateTime", "Endpoint", "ReaderEndpoint", "ResultMetadata"}
	auroraInstanceIgnore = []string{"DBInstanceArn", "DbiResourceId", "InstanceCreateTime", "Address", "ResultMetadata"}
)

// withRDSFormParam adds a parameter to the form of a request, for those the
// SDK in use does not have yet.
func withRDSFormParam(key, value string) func(*rds.Options) {
	add := func(ctx context.Context, in middleware.SerializeInput, next middleware.SerializeHandler) (middleware.SerializeOutput, middleware.Metadata, error) {
		req, ok := in.Request.(*smithyhttp.Request)
		if !ok {
			return middleware.SerializeOutput{}, middleware.Metadata{}, fmt.Errorf("unexpected request %T", in.Request)
		}

		body, err := io.ReadAll(req.GetStream())
		if err != nil {
			return middleware.SerializeOutput{}, middleware.Metadata{}, fmt.Errorf("read form: %w", err)
		}

		form := string(body) + "&" + url.Values{key: {value}}.Encode()

		if in.Request, err = req.SetStream(strings.NewReader(form)); err != nil {
			return middleware.SerializeOutput{}, middleware.Metadata{}, fmt.Errorf("set form: %w", err)
		}

		return next.HandleSerialize(ctx, in)
	}

	return func(o *rds.Options) {
		o.APIOptions = append(o.APIOptions, func(stack *middleware.Stack) error {
			return stack.Serialize.Add(middleware.SerializeMiddlewareFunc("AddFormParam", add), middleware.After)
		})
	}
}

func createAuroraCluster(t *testing.T, client *rds.Client, id, engine string) {
	t.Helper()

	if _, err := client.CreateDBCluster(t.Context(), &rds.CreateDBClusterInput{
		DBClusterIdentifier: aws.String(id),
		Engine:              aws.String(engine),
		MasterUsername:      aws.String("admin"),
		DatabaseName:        aws.String("app"),
		Port:                aws.Int32(6000),
	}); err != nil {
		t.Fatalf("failed to create cluster %s: %v", id, err)
	}
}

func createAuroraInstance(t *testing.T, client *rds.Client, id, clusterID string, tier *int32) (*rds.CreateDBInstanceOutput, error) {
	t.Helper()

	return client.CreateDBInstance(t.Context(), &rds.CreateDBInstanceInput{
		DBInstanceIdentifier: aws.String(id),
		DBInstanceClass:      aws.String("db.r5.large"),
		Engine:               aws.String("aurora-postgresql"),
		DBClusterIdentifier:  aws.String(clusterID),
		PromotionTier:        tier,
	})
}

func deleteRDSOnCleanup(t *testing.T, client *rds.Client, instanceIDs, clusterIDs []string) {
	t.Helper()

	t.Cleanup(func() {
		for _, id := range instanceIDs {
			_, _ = client.DeleteDBInstance(context.Background(), &rds.DeleteDBInstanceInput{DBInstanceIdentifier: aws.String(id), SkipFinalSnapshot: aws.Bool(true)})
		}

		for _, id := range clusterIDs {
			_, _ = client.ModifyDBCluster(context.Background(), &rds.ModifyDBClusterInput{DBClusterIdentifier: aws.String(id), DeletionProtection: aws.Bool(false)})
			_, _ = client.DeleteDBCluster(context.Background(), &rds.DeleteDBClusterInput{DBClusterIdentifier: aws.String(id), SkipFinalSnapshot: aws.Bool(true)})
		}
	})
}

func TestRDS_AuroraClusterMembers(t *testing.T) {
	client := newRDSClient(t)
	ctx := t.Context()

	const (
		clusterID, renamedClusterID = "test-aurora-members", "test-aurora-members-renamed"
		writerID, readerID          = "test-aurora-writer", "test-aurora-reader"
		preferredID, renamedID      = "test-aurora-preferred", "test-aurora-preferred-renamed"
	)

	deleteRDSOnCleanup(t, client, []string{writerID, readerID, preferredID, renamedID}, []string{clusterID, renamedClusterID})
	createAuroraCluster(t, client, clusterID, "aurora-postgresql")

	describeCluster := func(id string) *rds.DescribeDBClustersOutput {
		out, err := client.DescribeDBClusters(ctx, &rds.DescribeDBClustersInput{DBClusterIdentifier: aws.String(id)})
		if err != nil {
			t.Fatalf("failed to describe cluster %s: %v", id, err)
		}

		return out
	}
	describeInstance := func(id string) *rds.DescribeDBInstancesOutput {
		out, err := client.DescribeDBInstances(ctx, &rds.DescribeDBInstancesInput{DBInstanceIdentifier: aws.String(id)})
		if err != nil {
			t.Fatalf("failed to describe instance %s: %v", id, err)
		}

		return out
	}
	deleteInstance := func(id string) *rds.DeleteDBInstanceOutput {
		out, err := client.DeleteDBInstance(ctx, &rds.DeleteDBInstanceInput{DBInstanceIdentifier: aws.String(id), SkipFinalSnapshot: aws.Bool(true)})
		if err != nil {
			t.Fatalf("failed to delete instance %s: %v", id, err)
		}

		return out
	}

	_, missingClusterErr := createAuroraInstance(t, client, writerID, "test-aurora-members-missing", nil)
	_, tierErr := createAuroraInstance(t, client, writerID, clusterID, aws.Int32(16))

	for _, instance := range []struct {
		id   string
		tier *int32
	}{{id: writerID}, {id: readerID, tier: aws.Int32(2)}, {id: preferredID, tier: aws.Int32(0)}} {
		out, err := createAuroraInstance(t, client, instance.id, clusterID, instance.tier)
		if err != nil {
			t.Fatalf("failed to create instance %s: %v", instance.id, err)
		}

		golden.New(t, golden.WithIgnoreFields(auroraInstanceIgnore...)).Assert(t.Name()+"_"+instance.id, out)
	}

	golden.New(t, golden.WithIgnoreFields(auroraMemberIgnore...)).Assert(t.Name()+"_members", describeCluster(clusterID))

	_, inUseErr := client.DeleteDBCluster(ctx, &rds.DeleteDBClusterInput{DBClusterIdentifier: aws.String(clusterID), SkipFinalSnapshot: aws.Bool(true)})
	golden.New(t).Assert(t.Name()+"_errors", map[string]*rdsError{
		"missing_cluster": rdsErrorOf(t, missingClusterErr),
		"promotion_tier":  rdsErrorOf(t, tierErr),
		"cluster_in_use":  rdsErrorOf(t, inUseErr),
	})

	golden.New(t, golden.WithIgnoreFields(auroraInstanceIgnore...)).Assert(t.Name()+"_delete_writer", deleteInstance(writerID))
	golden.New(t, golden.WithIgnoreFields(auroraMemberIgnore...)).Assert(t.Name()+"_promoted", describeCluster(clusterID))

	resourceID := aws.ToString(describeInstance(preferredID).DBInstances[0].DbiResourceId)

	if _, err := client.ModifyDBInstance(ctx, &rds.ModifyDBInstanceInput{
		DBInstanceIdentifier:    aws.String(preferredID),
		NewDBInstanceIdentifier: aws.String(renamedID),
		ApplyImmediately:        aws.Bool(true),
	}); err != nil {
		t.Fatalf("failed to rename instance: %v", err)
	}

	if _, err := client.ModifyDBCluster(ctx, &rds.ModifyDBClusterInput{
		DBClusterIdentifier:    aws.String(clusterID),
		NewDBClusterIdentifier: aws.String(renamedClusterID),
		CopyTagsToSnapshot:     aws.Bool(true),
		ApplyImmediately:       aws.Bool(true),
	}); err != nil {
		t.Fatalf("failed to rename cluster: %v", err)
	}

	if _, err := client.ModifyDBInstance(ctx, &rds.ModifyDBInstanceInput{
		DBInstanceIdentifier:    aws.String(readerID),
		PromotionTier:           aws.Int32(3),
		AutoMinorVersionUpgrade: aws.Bool(false),
		CopyTagsToSnapshot:      aws.Bool(true),
		ApplyImmediately:        aws.Bool(true),
	}); err != nil {
		t.Fatalf("failed to modify instance: %v", err)
	}

	renamed := describeInstance(renamedID)
	if got := aws.ToString(renamed.DBInstances[0].DbiResourceId); got != resourceID || !strings.HasPrefix(got, "db-") {
		t.Errorf("DbiResourceId = %q after the rename, was %q", got, resourceID)
	}

	golden.New(t, golden.WithIgnoreFields(auroraInstanceIgnore...)).Assert(t.Name()+"_renamed_instance", renamed)
	golden.New(t, golden.WithIgnoreFields(auroraInstanceIgnore...)).Assert(t.Name()+"_modified_instance", describeInstance(readerID))
	golden.New(t, golden.WithIgnoreFields(auroraMemberIgnore...)).Assert(t.Name()+"_renamed_cluster", describeCluster(renamedClusterID))

	deleteInstance(renamedID)
	deleteInstance(readerID)

	deleted, err := client.DeleteDBCluster(ctx, &rds.DeleteDBClusterInput{DBClusterIdentifier: aws.String(renamedClusterID), SkipFinalSnapshot: aws.Bool(true)})
	if err != nil {
		t.Fatalf("failed to delete the emptied cluster: %v", err)
	}

	golden.New(t, golden.WithIgnoreFields(auroraMemberIgnore...)).Assert(t.Name()+"_delete_cluster", deleted)
}

func TestRDS_DeleteDBClusterWithInstances(t *testing.T) {
	client := newRDSClient(t)
	ctx := t.Context()

	const (
		clusterID, instanceID = "test-aurora-cascade", "test-aurora-cascade-instance"
		multiAZID             = "test-aurora-cascade-mysql"
		multiAZInstanceID     = "test-aurora-cascade-mysql-instance"
	)

	deleteRDSOnCleanup(t, client, []string{instanceID, multiAZInstanceID}, []string{clusterID, multiAZID})
	createAuroraCluster(t, client, clusterID, "aurora-postgresql")
	createAuroraCluster(t, client, multiAZID, "mysql")

	if _, err := createAuroraInstance(t, client, instanceID, clusterID, nil); err != nil {
		t.Fatalf("failed to create instance: %v", err)
	}

	// Only a cluster with instances says whether they can be deleted with it.
	if _, err := client.CreateDBInstance(ctx, &rds.CreateDBInstanceInput{
		DBInstanceIdentifier: aws.String(multiAZInstanceID),
		DBInstanceClass:      aws.String("db.r5.large"),
		Engine:               aws.String("mysql"),
		DBClusterIdentifier:  aws.String(multiAZID),
	}); err != nil {
		t.Fatalf("failed to create instance: %v", err)
	}

	protect := func(protected bool) {
		if _, err := client.ModifyDBCluster(ctx, &rds.ModifyDBClusterInput{
			DBClusterIdentifier: aws.String(clusterID),
			DeletionProtection:  aws.Bool(protected),
		}); err != nil {
			t.Fatalf("failed to set deletion protection: %v", err)
		}
	}
	deleteWithInstances := func(id string) (*rds.DeleteDBClusterOutput, error) {
		return client.DeleteDBCluster(ctx, &rds.DeleteDBClusterInput{
			DBClusterIdentifier: aws.String(id),
			SkipFinalSnapshot:   aws.Bool(true),
		}, withRDSFormParam("DeleteDBInstances", "true"))
	}
	describeInstance := func() error {
		_, err := client.DescribeDBInstances(ctx, &rds.DescribeDBInstancesInput{DBInstanceIdentifier: aws.String(instanceID)})

		return err
	}

	protect(true)

	_, protectedErr := deleteWithInstances(clusterID)
	_, notAuroraErr := deleteWithInstances(multiAZID)

	if err := describeInstance(); err != nil {
		t.Fatalf("a refused delete removed the instance: %v", err)
	}

	protect(false)

	deleted, err := deleteWithInstances(clusterID)
	if err != nil {
		t.Fatalf("failed to delete the cluster with its instances: %v", err)
	}

	golden.New(t, golden.WithIgnoreFields(auroraMemberIgnore...)).Assert(t.Name()+"_delete", deleted)
	golden.New(t).Assert(t.Name()+"_errors", map[string]*rdsError{
		"protected":  rdsErrorOf(t, protectedErr),
		"not_aurora": rdsErrorOf(t, notAuroraErr),
		"instance":   rdsErrorOf(t, describeInstance()),
	})
}

// The describe calls answer with what passes their filters, which other tests
// sharing the server do not, since every filter here names this test's own.
func TestRDS_DescribeFilters(t *testing.T) {
	client := newRDSClient(t)
	ctx := t.Context()

	const (
		clusterID, memberID = "test-filter-cluster", "test-filter-member"
		firstID, secondID   = "test-filter-first", "test-filter-second"
	)

	deleteRDSOnCleanup(t, client, []string{memberID, firstID, secondID}, []string{clusterID})
	createAuroraCluster(t, client, clusterID, "aurora-postgresql")

	if _, err := createAuroraInstance(t, client, memberID, clusterID, nil); err != nil {
		t.Fatalf("failed to create the member: %v", err)
	}

	standalone := map[string]*rds.CreateDBInstanceOutput{}

	for _, id := range []string{firstID, secondID} {
		out, err := client.CreateDBInstance(ctx, &rds.CreateDBInstanceInput{
			DBInstanceIdentifier: aws.String(id),
			DBInstanceClass:      aws.String("db.t3.micro"),
			Engine:               aws.String("mysql"),
		})
		if err != nil {
			t.Fatalf("failed to create instance %s: %v", id, err)
		}

		standalone[id] = out
	}

	filter := func(name string, values ...string) types.Filter {
		return types.Filter{Name: aws.String(name), Values: values}
	}
	instances := func(id *string, filters ...types.Filter) []string {
		out, err := client.DescribeDBInstances(ctx, &rds.DescribeDBInstancesInput{DBInstanceIdentifier: id, Filters: filters})
		if err != nil {
			t.Fatalf("failed to describe instances: %v", err)
		}

		ids := []string{}
		for _, instance := range out.DBInstances {
			ids = append(ids, aws.ToString(instance.DBInstanceIdentifier))
		}

		slices.Sort(ids)

		return ids
	}
	clusters := func(filters ...types.Filter) []string {
		out, err := client.DescribeDBClusters(ctx, &rds.DescribeDBClustersInput{Filters: filters})
		if err != nil {
			t.Fatalf("failed to describe clusters: %v", err)
		}

		ids := []string{}
		for _, cluster := range out.DBClusters {
			ids = append(ids, aws.ToString(cluster.DBClusterIdentifier))
		}

		return ids
	}

	first := standalone[firstID].DBInstance
	second := standalone[secondID].DBInstance
	clusterARN := strings.Replace(aws.ToString(first.DBInstanceArn), ":db:"+firstID, ":cluster:"+clusterID, 1)

	got := map[string][]string{
		"cluster_id":        instances(nil, filter("db-cluster-id", clusterID)),
		"cluster_arn":       instances(nil, filter("db-cluster-id", clusterARN)),
		"instance_id_arn":   instances(nil, filter("db-instance-id", firstID, aws.ToString(second.DBInstanceArn))),
		"resource_id":       instances(nil, filter("dbi-resource-id", aws.ToString(first.DbiResourceId))),
		"engine":            instances(nil, filter("db-instance-id", firstID, memberID), filter("engine", "mysql")),
		"domain":            instances(nil, filter("domain", "d-1234567890")),
		"identifier_and_id": instances(aws.String(firstID), filter("dbi-resource-id", aws.ToString(second.DbiResourceId))),
		"clusters":          clusters(filter("db-cluster-id", clusterID)),
		"clusters_engine":   clusters(filter("db-cluster-id", clusterID), filter("engine", "mysql")),
	}

	if _, err := client.DeleteDBInstance(ctx, &rds.DeleteDBInstanceInput{DBInstanceIdentifier: aws.String(firstID), SkipFinalSnapshot: aws.Bool(true)}); err != nil {
		t.Fatalf("failed to delete %s: %v", firstID, err)
	}

	got["deleted_resource_id"] = instances(nil, filter("dbi-resource-id", aws.ToString(first.DbiResourceId)))

	golden.New(t).Assert(t.Name()+"_matches", got)

	_, instanceErr := client.DescribeDBInstances(ctx, &rds.DescribeDBInstancesInput{Filters: []types.Filter{filter("no-such-filter", "x")}})
	_, clusterErr := client.DescribeDBClusters(ctx, &rds.DescribeDBClustersInput{Filters: []types.Filter{filter("dbi-resource-id", "x")}})

	golden.New(t).Assert(t.Name()+"_errors", map[string]*rdsError{
		"instances": rdsErrorOf(t, instanceErr),
		"clusters":  rdsErrorOf(t, clusterErr),
	})
}

func TestRDS_DescribeGlobalClusters(t *testing.T) {
	client := newRDSClient(t)
	ctx := t.Context()

	list, err := client.DescribeGlobalClusters(ctx, &rds.DescribeGlobalClustersInput{})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_list", list)

	_, missingErr := client.DescribeGlobalClusters(ctx, &rds.DescribeGlobalClustersInput{GlobalClusterIdentifier: aws.String("test-missing-global-cluster")})
	golden.New(t).Assert(t.Name()+"_missing", rdsErrorOf(t, missingErr))
}
