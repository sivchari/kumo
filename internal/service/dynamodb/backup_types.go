package dynamodb

import "time"

// Table settings the backup operations name.
const (
	statusUpdating           = "UPDATING"
	billingModeProvisioned   = "PROVISIONED"
	billingModePayPerRequest = "PAY_PER_REQUEST"
	defaultTableClass        = "STANDARD"
	ttlStatusEnabled         = "ENABLED"
	ttlStatusDisabled        = "DISABLED"

	millisPerSecond = 1000.0
)

// BackupStatus values reported by the backup operations.
const (
	backupStatusAvailable = "AVAILABLE"
	backupStatusDeleted   = "DELETED"
)

// BackupType values a backup is stored with and ListBackups filters on.
const (
	backupTypeUser      = "USER"
	backupTypeSystem    = "SYSTEM"
	backupTypeAWSBackup = "AWS_BACKUP"
	backupTypeAll       = "ALL"
)

// Error codes of the backup operations.
const (
	errCodeBackupNotFound     = "BackupNotFoundException"
	errCodeTableNotFound      = "TableNotFoundException"
	errCodeTableAlreadyExists = "TableAlreadyExistsException"
	errCodeTableInUse         = "TableInUseException"
)

// Backup is an on-demand backup of a table.
//
// It owns a deep copy of the source table's schema and items, so it is
// unaffected by later writes to, or the deletion of, the source table.
type Backup struct {
	ARN       string
	Name      string
	Type      string
	CreatedAt time.Time
	SizeBytes int64
	// Source is the table as it stood when the backup was requested.
	Source *Table
	// Items are the items the source table held when the backup was requested.
	Items map[string]Item
}

// TableRestore records the backup a table was restored from.
type TableRestore struct {
	SourceBackupArn string
	SourceTableArn  string
	RestoreDateTime time.Time
}
