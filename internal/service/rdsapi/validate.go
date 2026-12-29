package rdsapi

import "fmt"

// The ranges the API references of RDS, Neptune and DocumentDB give.
const (
	minPort            = 1150
	maxPort            = 65535
	minBackupRetention = 1
	maxBackupRetention = 35
	minPromotionTier   = 0
	maxPromotionTier   = 15
)

// CheckPort returns an InvalidParameterValue error if port is set to one a
// database cannot listen on.
func CheckPort(port *int32) error {
	return CheckRange("Port", port, minPort, maxPort)
}

// Check returns an InvalidParameterValue error if a setting of s is out of range.
func (s *ClusterSettings) Check() error {
	return CheckRange("BackupRetentionPeriod", s.BackupRetentionPeriod, minBackupRetention, maxBackupRetention)
}

// Check returns an InvalidParameterValue error if a setting of s is out of range.
func (s *InstanceSettings) Check() error {
	return CheckRange("PromotionTier", s.PromotionTier, minPromotionTier, maxPromotionTier)
}

// CheckRange returns an InvalidParameterValue error if the parameter name is set
// to a value outside lowest to highest.
func CheckRange(name string, value *int32, lowest, highest int32) error {
	if value == nil || (*value >= lowest && *value <= highest) {
		return nil
	}

	message := fmt.Sprintf("Invalid value %d for %s. Must be between %d and %d.", *value, name, lowest, highest)

	return codedError(codeInvalidParameterValue, message)
}
