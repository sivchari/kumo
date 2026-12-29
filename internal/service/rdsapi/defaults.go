package rdsapi

import (
	"strings"

	"github.com/google/uuid"
)

// DefaultBackupRetention is how many days AWS keeps automated backups unless a
// request says otherwise.
const DefaultBackupRetention int32 = 1

// The windows of automated backups and of maintenance of a resource that names
// none. AWS picks 30 minutes at random in a block of hours of the region, which
// starts at 03:00 UTC in us-east-1; kumo always picks the same, so that
// responses can be compared.
const (
	DefaultDailyWindow  = "07:00-07:30"
	DefaultWeeklyWindow = "mon:09:00-mon:09:30"
)

// ClusterResourceIDPrefix starts the DbClusterResourceId of a DB cluster.
const ClusterResourceIDPrefix = "cluster-"

// resourceIDLength is how many characters follow the prefix of a resource ID.
const resourceIDLength = 26

// ResourceID returns the ID a resource keeps for its lifetime, whatever it is
// renamed to, made of prefix and characters taken from id.
func ResourceID(prefix string, id uuid.UUID) string {
	return prefix + strings.ToUpper(strings.ReplaceAll(id.String(), "-", ""))[:resourceIDLength]
}
