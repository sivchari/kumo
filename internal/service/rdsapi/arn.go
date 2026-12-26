package rdsapi

import (
	"fmt"
	"strings"

	"github.com/sivchari/kumo/internal/service"
)

// Resource types in the ARNs of DB instances, clusters and cluster snapshots.
const (
	ARNTypeInstance        = "db"
	ARNTypeCluster         = "cluster"
	ARNTypeClusterSnapshot = "cluster-snapshot"
)

// arnPrefix starts the ARN of a resource of any of the three services: Neptune
// and DocumentDB ARNs name rds too.
const arnPrefix = "arn:aws:rds:"

// ARN returns the ARN of a resource.
func ARN(region, resourceType, id string) string {
	return fmt.Sprintf("%s%s:%s:%s:%s", arnPrefix, region, service.AccountID(), resourceType, id)
}

// UpgradeARN returns arn naming rds if it names legacyService, as the ARNs in
// data saved by earlier versions do, and arn itself otherwise.
func UpgradeARN(arn, legacyService string) string {
	rest, found := strings.CutPrefix(arn, "arn:aws:"+legacyService+":")
	if !found {
		return arn
	}

	return arnPrefix + rest
}
