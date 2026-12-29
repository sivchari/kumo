package rds

import (
	"context"
	"fmt"
	"io"
	"net/url"
	"os"

	"github.com/sivchari/kumo/internal/service"
	"github.com/sivchari/kumo/internal/service/rdsapi"
)

// serviceName is the service name, and the service segment of RDS ARNs.
const serviceName = "rds"

// Compile-time interface checks.
var (
	_ io.Closer                  = (*Service)(nil)
	_ service.QueryResourceOwner = (*Service)(nil)
)

func init() {
	var opts []Option
	if dir := os.Getenv("KUMO_DATA_DIR"); dir != "" {
		opts = append(opts, WithDataDir(dir))
	}

	storage := NewMemoryStorage(opts...)
	rdsapi.Registered.Join(storage)
	service.Register(New(storage))
}

// Service implements the RDS service.
type Service struct {
	storage Storage
	subnets SubnetResolver
}

// New creates a new RDS service.
func New(storage Storage) *Service {
	return &Service{
		storage: storage,
	}
}

// Name returns the service name.
func (s *Service) Name() string {
	return serviceName
}

// Storage exposes the underlying storage so that other services can act on the
// same DB instances.
func (s *Service) Storage() Storage {
	return s.storage
}

// RegisterRoutes registers routes with the router.
// RDS uses Query protocol, so routes are registered via DispatchAction.
func (s *Service) RegisterRoutes(_ service.Router) {
	// RDS uses Query protocol, routing is handled by DispatchAction.
}

// TargetPrefix returns the X-Amz-Target header prefix for RDS.
// RDS uses Action parameter instead of X-Amz-Target header.
func (s *Service) TargetPrefix() string {
	return "AmazonRDSv19"
}

// Actions returns the list of action names this service handles.
func (s *Service) Actions() []string {
	return []string{
		"CreateDBInstance",
		"DeleteDBInstance",
		"DescribeDBInstances",
		"ModifyDBInstance",
		"StartDBInstance",
		"StopDBInstance",
		"RebootDBInstance",
		"StartDBCluster",
		"StopDBCluster",
		"CreateDBClusterSnapshot",
		"CreateDBCluster",
		"DeleteDBCluster",
		"DescribeDBClusters",
		"ModifyDBCluster",
		"DescribeGlobalClusters",
		"CreateDBSnapshot",
		"DeleteDBSnapshot",
		"DescribeDBSnapshots",
		"DeleteDBClusterSnapshot",
		"DescribeDBClusterSnapshots",
		"DescribeDBSnapshotAttributes",
		"ModifyDBSnapshotAttribute",
		"CreateDBSubnetGroup",
		"DescribeDBSubnetGroups",
		"ModifyDBSubnetGroup",
		"DeleteDBSubnetGroup",
		"CreateDBParameterGroup",
		"DescribeDBParameterGroups",
		"ModifyDBParameterGroup",
		"ResetDBParameterGroup",
		"DeleteDBParameterGroup",
		"DescribeDBParameters",
		"CreateDBClusterParameterGroup",
		"DescribeDBClusterParameterGroups",
		"ModifyDBClusterParameterGroup",
		"ResetDBClusterParameterGroup",
		"DeleteDBClusterParameterGroup",
		"DescribeDBClusterParameters",
		"ListTagsForResource",
		"AddTagsToResource",
		"RemoveTagsFromResource",
	}
}

// ServiceIdentifier returns the SDK service identifier for User-Agent disambiguation.
func (s *Service) ServiceIdentifier() string {
	return serviceName
}

// QueryProtocol is a marker method that indicates RDS uses AWS Query protocol.
func (s *Service) QueryProtocol() {}

// HoldsQueryResource reports whether params name a DB instance, cluster or
// cluster snapshot of RDS, or the ARN of any resource of RDS that can be tagged.
func (s *Service) HoldsQueryResource(ctx context.Context, params url.Values) bool {
	if arn := params.Get("ResourceName"); arn != "" {
		_, err := s.storage.ListTagsForResource(ctx, arn)

		return err == nil
	}

	if id := params.Get(rdsapi.ParamClusterSnapshot); id != "" {
		_, err := s.storage.DescribeDBClusterSnapshots(ctx, id)

		return err == nil
	}

	if id := params.Get("DBInstanceIdentifier"); id != "" {
		if _, err := s.storage.DescribeDBInstances(ctx, id); err == nil {
			return true
		}
	}

	if id := params.Get("DBClusterIdentifier"); id != "" {
		_, err := s.storage.DescribeDBClusters(ctx, id)

		return err == nil
	}

	return false
}

// HoldsQueryResourceAsSpelled reports whether a resource params name is held
// under the identifier exactly as they spell it.
func (s *Service) HoldsQueryResourceAsSpelled(ctx context.Context, params url.Values) bool {
	return rdsapi.HeldAsSpelled(params, func(resourceType, id string) string {
		switch resourceType {
		case rdsapi.ARNTypeInstance:
			if instances, err := s.storage.DescribeDBInstances(ctx, id); err == nil {
				return instances[0].DBInstanceIdentifier
			}
		case rdsapi.ARNTypeCluster:
			if clusters, err := s.storage.DescribeDBClusters(ctx, id); err == nil {
				return clusters[0].DBClusterIdentifier
			}
		case rdsapi.ARNTypeClusterSnapshot:
			if snapshots, err := s.storage.DescribeDBClusterSnapshots(ctx, id); err == nil {
				return snapshots[0].DBClusterSnapshotIdentifier
			}
		}

		return ""
	})
}

// OwnsEngine reports false: RDS takes the engines no other service owns by
// being the service its signing name is called after.
func (s *Service) OwnsEngine(string) bool { return false }

// Close saves the storage state if persistence is enabled.
func (s *Service) Close() error {
	if c, ok := s.storage.(io.Closer); ok {
		if err := c.Close(); err != nil {
			return fmt.Errorf("failed to close storage: %w", err)
		}
	}

	return nil
}

// Meta returns the service's documentation metadata.
func (s *Service) Meta() service.Meta {
	return service.Meta{
		Display:     "RDS",
		Category:    "Database",
		Description: "Relational database service",
	}
}
