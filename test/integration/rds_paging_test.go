//go:build integration

package integration

import (
	"context"
	"fmt"
	"slices"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/docdb"
	docdbtypes "github.com/aws/aws-sdk-go-v2/service/docdb/types"
	"github.com/aws/aws-sdk-go-v2/service/neptune"
	neptunetypes "github.com/aws/aws-sdk-go-v2/service/neptune/types"
	"github.com/aws/aws-sdk-go-v2/service/rds"
	"github.com/aws/aws-sdk-go-v2/service/rds/types"
)

// pagedPage is a page of identifiers and the marker of the next one.
type pagedPage struct {
	ids    []string
	marker *string
}

// pagedService is what paging the instances and clusters of a service takes.
type pagedService struct {
	name           string
	createCluster  func(t *testing.T, id string)
	createInstance func(t *testing.T, id, clusterID string)
	clusters       func(ids []string, maxRecords int32, marker *string) (pagedPage, error)
	instances      func(clusterIDs []string, maxRecords int32, marker *string) (pagedPage, error)
}

// pagedCount is one more than the smallest page holds.
const pagedCount = 21

// Every describe of instances and clusters pages them in the order of their
// identifiers.
func TestRDSFamily_DescribePaging(t *testing.T) {
	for _, service := range []pagedService{pagedRDS(t), pagedNeptune(t), pagedDocDB(t)} {
		t.Run(service.name, func(t *testing.T) {
			clusterIDs := make([]string, 0, pagedCount)
			instanceIDs := make([]string, 0, pagedCount)

			for i := range pagedCount {
				clusterIDs = append(clusterIDs, fmt.Sprintf("test-page-%02d-%s", i, service.name))
				instanceIDs = append(instanceIDs, fmt.Sprintf("test-page-%02d-%s-instance", i, service.name))
			}

			// Out of order, so that the order comes from the describe. The
			// instances share a cluster, so that one filter names them all.
			order := []int{3, 20, 0, 11, 7, 1, 19, 2, 18, 4, 17, 5, 16, 6, 15, 8, 14, 9, 13, 10, 12}
			for _, i := range order {
				service.createCluster(t, clusterIDs[i])
			}

			for _, i := range order {
				service.createInstance(t, instanceIDs[i], clusterIDs[0])
			}

			assertPages(t, "clusters", clusterIDs, func(maxRecords int32, marker *string) (pagedPage, error) {
				return service.clusters(clusterIDs, maxRecords, marker)
			})
			assertPages(t, "instances", instanceIDs, func(maxRecords int32, marker *string) (pagedPage, error) {
				return service.instances(clusterIDs[:1], maxRecords, marker)
			})
		})
	}
}

// assertPages checks that describe returns want in pages of the smallest size,
// and refuses a page smaller than that.
func assertPages(t *testing.T, what string, want []string, describe func(int32, *string) (pagedPage, error)) {
	t.Helper()

	var got []string

	var sizes []int

	var marker *string

	for {
		page, err := describe(pagedCount-1, marker)
		if err != nil {
			t.Fatalf("failed to describe %s: %v", what, err)
		}

		got, sizes, marker = append(got, page.ids...), append(sizes, len(page.ids)), page.marker
		if marker == nil || len(sizes) > len(want) {
			break
		}
	}

	if !slices.Equal(got, want) {
		t.Errorf("%s = %v, want %v", what, got, want)
	}

	if sizes[0] != pagedCount-1 {
		t.Errorf("size of the first page of %s = %d, want %d", what, sizes[0], pagedCount-1)
	}

	if _, err := describe(pagedCount-2, nil); err == nil || rdsErrorOf(t, err).Code != "InvalidParameterValue" {
		t.Errorf("too small a page of %s: error = %v, want InvalidParameterValue", what, err)
	}
}

func pagedRDS(t *testing.T) pagedService {
	t.Helper()

	client := newRDSClient(t)

	return pagedService{
		name: "rds",
		createCluster: func(t *testing.T, id string) {
			t.Helper()
			createRDSClusterForDelete(t, client, id)
		},
		createInstance: func(t *testing.T, id, clusterID string) {
			t.Helper()
			createRDSInstanceForDelete(t, client, id, clusterID)
		},
		clusters: func(ids []string, maxRecords int32, marker *string) (pagedPage, error) {
			out, err := client.DescribeDBClusters(context.Background(), &rds.DescribeDBClustersInput{
				Filters:    []types.Filter{{Name: aws.String("db-cluster-id"), Values: ids}},
				MaxRecords: aws.Int32(maxRecords), Marker: marker,
			})
			if err != nil {
				return pagedPage{}, fmt.Errorf("describe: %w", err)
			}

			page := pagedPage{marker: out.Marker}
			for i := range out.DBClusters {
				page.ids = append(page.ids, aws.ToString(out.DBClusters[i].DBClusterIdentifier))
			}

			return page, nil
		},
		instances: func(clusterIDs []string, maxRecords int32, marker *string) (pagedPage, error) {
			out, err := client.DescribeDBInstances(context.Background(), &rds.DescribeDBInstancesInput{
				Filters:    []types.Filter{{Name: aws.String("db-cluster-id"), Values: clusterIDs}},
				MaxRecords: aws.Int32(maxRecords), Marker: marker,
			})
			if err != nil {
				return pagedPage{}, fmt.Errorf("describe: %w", err)
			}

			page := pagedPage{marker: out.Marker}
			for i := range out.DBInstances {
				page.ids = append(page.ids, aws.ToString(out.DBInstances[i].DBInstanceIdentifier))
			}

			return page, nil
		},
	}
}

func pagedNeptune(t *testing.T) pagedService {
	t.Helper()

	client := newNeptuneClient(t)

	return pagedService{
		name: "neptune",
		createCluster: func(t *testing.T, id string) {
			t.Helper()
			createNeptuneClusterForDelete(t, client, id)
		},
		createInstance: func(t *testing.T, id, clusterID string) {
			t.Helper()

			if _, err := client.CreateDBInstance(t.Context(), &neptune.CreateDBInstanceInput{
				DBInstanceIdentifier: aws.String(id), DBClusterIdentifier: aws.String(clusterID),
				DBInstanceClass: aws.String("db.r5.large"), Engine: aws.String("neptune"),
			}); err != nil {
				t.Fatalf("failed to create instance %s: %v", id, err)
			}

			t.Cleanup(func() {
				_, _ = client.DeleteDBInstance(context.Background(), &neptune.DeleteDBInstanceInput{DBInstanceIdentifier: aws.String(id)})
			})
		},
		clusters: func(ids []string, maxRecords int32, marker *string) (pagedPage, error) {
			out, err := client.DescribeDBClusters(context.Background(), &neptune.DescribeDBClustersInput{
				Filters:    []neptunetypes.Filter{{Name: aws.String("db-cluster-id"), Values: ids}},
				MaxRecords: aws.Int32(maxRecords), Marker: marker,
			})
			if err != nil {
				return pagedPage{}, fmt.Errorf("describe: %w", err)
			}

			page := pagedPage{marker: out.Marker}
			for i := range out.DBClusters {
				page.ids = append(page.ids, aws.ToString(out.DBClusters[i].DBClusterIdentifier))
			}

			return page, nil
		},
		instances: func(clusterIDs []string, maxRecords int32, marker *string) (pagedPage, error) {
			out, err := client.DescribeDBInstances(context.Background(), &neptune.DescribeDBInstancesInput{
				Filters:    []neptunetypes.Filter{{Name: aws.String("db-cluster-id"), Values: clusterIDs}},
				MaxRecords: aws.Int32(maxRecords), Marker: marker,
			})
			if err != nil {
				return pagedPage{}, fmt.Errorf("describe: %w", err)
			}

			page := pagedPage{marker: out.Marker}
			for i := range out.DBInstances {
				page.ids = append(page.ids, aws.ToString(out.DBInstances[i].DBInstanceIdentifier))
			}

			return page, nil
		},
	}
}

func pagedDocDB(t *testing.T) pagedService {
	t.Helper()

	client := newDocDBClient(t)

	return pagedService{
		name: "docdb",
		createCluster: func(t *testing.T, id string) {
			t.Helper()
			createDocDBClusterForDelete(t, client, id)
		},
		createInstance: func(t *testing.T, id, clusterID string) {
			t.Helper()

			if _, err := client.CreateDBInstance(t.Context(), &docdb.CreateDBInstanceInput{
				DBInstanceIdentifier: aws.String(id), DBClusterIdentifier: aws.String(clusterID),
				DBInstanceClass: aws.String("db.r5.large"), Engine: aws.String("docdb"),
			}); err != nil {
				t.Fatalf("failed to create instance %s: %v", id, err)
			}

			t.Cleanup(func() {
				_, _ = client.DeleteDBInstance(context.Background(), &docdb.DeleteDBInstanceInput{DBInstanceIdentifier: aws.String(id)})
			})
		},
		clusters: func(ids []string, maxRecords int32, marker *string) (pagedPage, error) {
			out, err := client.DescribeDBClusters(context.Background(), &docdb.DescribeDBClustersInput{
				Filters:    []docdbtypes.Filter{{Name: aws.String("db-cluster-id"), Values: ids}},
				MaxRecords: aws.Int32(maxRecords), Marker: marker,
			})
			if err != nil {
				return pagedPage{}, fmt.Errorf("describe: %w", err)
			}

			page := pagedPage{marker: out.Marker}
			for i := range out.DBClusters {
				page.ids = append(page.ids, aws.ToString(out.DBClusters[i].DBClusterIdentifier))
			}

			return page, nil
		},
		instances: func(clusterIDs []string, maxRecords int32, marker *string) (pagedPage, error) {
			out, err := client.DescribeDBInstances(context.Background(), &docdb.DescribeDBInstancesInput{
				Filters:    []docdbtypes.Filter{{Name: aws.String("db-cluster-id"), Values: clusterIDs}},
				MaxRecords: aws.Int32(maxRecords), Marker: marker,
			})
			if err != nil {
				return pagedPage{}, fmt.Errorf("describe: %w", err)
			}

			page := pagedPage{marker: out.Marker}
			for i := range out.DBInstances {
				page.ids = append(page.ids, aws.ToString(out.DBInstances[i].DBInstanceIdentifier))
			}

			return page, nil
		},
	}
}
