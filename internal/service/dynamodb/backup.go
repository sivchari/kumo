package dynamodb

import (
	"context"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/sivchari/kumo/internal/service"
)

const (
	nameMinLength = 3
	nameMaxLength = 255

	backupARNMinLength = 37
	backupARNMaxLength = 1024

	maxListBackupsLimit = 100

	// backupSuffixLength is the number of hex characters that disambiguate
	// backups requested in the same millisecond.
	backupSuffixLength = 8

	arnFieldCount = 6
)

var (
	// namePattern is the pattern DynamoDB holds BackupName and TargetTableName to.
	namePattern = regexp.MustCompile(`^[a-zA-Z0-9_.-]+$`)

	// backupARNPattern matches
	// arn:<partition>:dynamodb:<region>:<account>:table/<table>/backup/<millis>-<hex>.
	backupARNPattern = regexp.MustCompile(`^arn:[^:]+:dynamodb:[^:]*:[^:]*:table/[^/]+/backup/[0-9]+-[0-9a-f]+$`)
)

const (
	namePatternText   = "[a-zA-Z0-9_.-]+"
	invalidBackupARN  = "Invalid Backup ARN"
	invalidBackupType = "Value '%s' at 'backupType' failed to satisfy constraint: " +
		"Member must satisfy enum value set: [USER, SYSTEM, AWS_BACKUP, ALL]"
)

// CreateBackup takes an on-demand backup of a table.
//
// The backup is AVAILABLE as soon as the call returns, because kumo copies the
// table synchronously.
func (m *MemoryStorage) CreateBackup(_ context.Context, tableName, backupName string) (*BackupDetails, error) {
	if err := validateName("backupName", backupName); err != nil {
		return nil, err
	}

	name := resolveTableName(tableName)

	m.mu.Lock()
	defer m.mu.Unlock()

	td, exists := m.Tables[name]
	if !exists {
		return nil, &TableError{Code: errCodeTableNotFound, Message: "Table not found: " + tableName}
	}

	if td.Table.TableStatus != statusActive && td.Table.TableStatus != statusUpdating {
		return nil, &TableError{
			Code:    errCodeTableInUse,
			Message: "Table is being created or deleted: " + tableName,
		}
	}

	if td.Table.TableID == "" {
		td.Table.TableID = uuid.NewString()
	}

	now := time.Now().Truncate(time.Millisecond)

	source := cloneTable(td.Table)
	source.ItemCount = int64(len(td.Items))

	items := make(map[string]Item, len(td.Items))
	for key, item := range td.Items {
		items[key] = m.copyItem(item)
	}

	backup := &Backup{
		ARN:       newBackupARN(td.Table.TableARN, now),
		Name:      backupName,
		Type:      backupTypeUser,
		CreatedAt: now,
		SizeBytes: td.Table.TableSizeBytes,
		Source:    source,
		Items:     items,
	}

	m.Backups[backup.ARN] = backup

	m.saveLocked()

	details := backup.details(backupStatusAvailable)

	return &details, nil
}

// DescribeBackup describes a backup and the table it was taken from.
func (m *MemoryStorage) DescribeBackup(_ context.Context, backupArn string) (*BackupDescription, error) {
	if err := validateBackupARN(backupArn); err != nil {
		return nil, err
	}

	m.mu.RLock()
	defer m.mu.RUnlock()

	backup, exists := m.Backups[backupArn]
	if !exists {
		return nil, backupNotFound(backupArn)
	}

	desc := backup.describe(backupStatusAvailable)

	return &desc, nil
}

// DeleteBackup deletes a backup and returns its description in the DELETED status.
func (m *MemoryStorage) DeleteBackup(_ context.Context, backupArn string) (*BackupDescription, error) {
	if err := validateBackupARN(backupArn); err != nil {
		return nil, err
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	backup, exists := m.Backups[backupArn]
	if !exists {
		return nil, backupNotFound(backupArn)
	}

	delete(m.Backups, backupArn)

	m.saveLocked()

	desc := backup.describe(backupStatusDeleted)

	return &desc, nil
}

// ListBackups lists backups in ascending BackupArn order.
//
// The returned ARN is empty when the page is the last one.
func (m *MemoryStorage) ListBackups(_ context.Context, req *ListBackupsRequest) ([]BackupSummary, string, error) {
	filter, err := newBackupFilter(req)
	if err != nil {
		return nil, "", err
	}

	m.mu.RLock()
	defer m.mu.RUnlock()

	arns := make([]string, 0, len(m.Backups))

	for arn, backup := range m.Backups {
		if arn > req.ExclusiveStartBackupArn && filter.matches(backup) {
			arns = append(arns, arn)
		}
	}

	sort.Strings(arns)

	var lastEvaluated string

	if len(arns) > filter.limit {
		arns = arns[:filter.limit]
		lastEvaluated = arns[len(arns)-1]
	}

	summaries := make([]BackupSummary, 0, len(arns))
	for _, arn := range arns {
		summaries = append(summaries, m.Backups[arn].summary(backupStatusAvailable))
	}

	return summaries, lastEvaluated, nil
}

// RestoreTableFromBackup creates a new table from a backup.
//
// The restored table holds the backup's schema and items. Tags, streams, TTL
// and deletion protection are not carried over, as AWS requires the caller to
// set them up again on the restored table.
func (m *MemoryStorage) RestoreTableFromBackup(_ context.Context, req *RestoreTableFromBackupRequest) (*Table, error) {
	if err := validateBackupARN(req.BackupArn); err != nil {
		return nil, err
	}

	if err := validateName("targetTableName", req.TargetTableName); err != nil {
		return nil, err
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	backup, exists := m.Backups[req.BackupArn]
	if !exists {
		return nil, backupNotFound(req.BackupArn)
	}

	if _, taken := m.Tables[req.TargetTableName]; taken {
		return nil, &TableError{
			Code:    errCodeTableAlreadyExists,
			Message: "Table already exists: " + req.TargetTableName,
		}
	}

	table, err := m.restoredTable(backup, req)
	if err != nil {
		return nil, err
	}

	items := make(map[string]Item, len(backup.Items))
	for key, item := range backup.Items {
		items[key] = m.copyItem(item)
	}

	table.ItemCount = int64(len(items))

	m.Tables[table.Name] = &tableData{Table: table, Items: items}

	m.saveLocked()

	return table, nil
}

// restoredTable builds the table a restore creates from the backup's source
// table and the request's overrides.
func (m *MemoryStorage) restoredTable(backup *Backup, req *RestoreTableFromBackupRequest) (*Table, error) {
	source := backup.Source

	billingMode, throughput, err := restoredCapacity(source, req)
	if err != nil {
		return nil, err
	}

	gsis, err := restoredGlobalIndexes(source, req, billingMode, throughput)
	if err != nil {
		return nil, err
	}

	lsis, err := restoredLocalIndexes(source, req)
	if err != nil {
		return nil, err
	}

	now := time.Now()
	restored := cloneTable(source)

	return &Table{
		Name:                   req.TargetTableName,
		TableID:                uuid.NewString(),
		KeySchema:              restored.KeySchema,
		AttributeDefinitions:   restored.AttributeDefinitions,
		ProvisionedThroughput:  throughput,
		GlobalSecondaryIndexes: gsis,
		LocalSecondaryIndexes:  lsis,
		CreationDateTime:       now,
		TableStatus:            statusActive,
		TableARN:               fmt.Sprintf("arn:aws:dynamodb:%s:%s:table/%s", m.region, service.AccountID(), req.TargetTableName),
		BillingMode:            billingMode,
		TableClass:             defaultTableClass,
		TableClassUpdatedAt:    now,
		WarmThroughput:         warmThroughputForCreate(nil),
		Restore: &TableRestore{
			SourceBackupArn: backup.ARN,
			SourceTableArn:  source.TableARN,
			RestoreDateTime: backup.CreatedAt,
		},
	}, nil
}

// restoredCapacity resolves the billing mode and provisioned throughput of a
// restored table from the backup and the request's overrides.
func restoredCapacity(source *Table, req *RestoreTableFromBackupRequest) (string, *ProvisionedThroughput, error) {
	billingMode := sourceBillingMode(source)

	switch req.BillingModeOverride {
	case "":
	case billingModeProvisioned, billingModePayPerRequest:
		billingMode = req.BillingModeOverride
	default:
		return "", nil, newValidationException(fmt.Sprintf(
			"1 validation error detected: Value '%s' at 'billingModeOverride' failed to satisfy constraint: "+
				"Member must satisfy enum value set: [PROVISIONED, PAY_PER_REQUEST]", req.BillingModeOverride))
	}

	if billingMode == billingModePayPerRequest {
		if req.ProvisionedThroughputOverride != nil {
			return "", nil, newValidationException(
				"One or more parameter values were invalid: ProvisionedThroughput cannot be specified " +
					"when BillingMode is PAY_PER_REQUEST")
		}

		return billingMode, nil, nil
	}

	throughput := clonePtr(req.ProvisionedThroughputOverride)
	if throughput == nil && source.ProvisionedThroughput != nil && source.ProvisionedThroughput.ReadCapacityUnits > 0 {
		throughput = clonePtr(source.ProvisionedThroughput)
	}

	if throughput == nil {
		return "", nil, newValidationException(
			"One or more parameter values were invalid: ProvisionedThroughput must be specified " +
				"when BillingMode is PROVISIONED")
	}

	if err := validateThroughput(throughput); err != nil {
		return "", nil, err
	}

	return billingMode, throughput, nil
}

// restoredGlobalIndexes selects the backup's global secondary indexes a
// restore keeps.
//
// With no override every index is kept. An override lists the indexes to keep
// by name and may restate their provisioned throughput; the key schema and
// projection always come from the backup.
func restoredGlobalIndexes(
	source *Table, req *RestoreTableFromBackupRequest, billingMode string, tableThroughput *ProvisionedThroughput,
) ([]GlobalSecondaryIndex, error) {
	recorded := make(map[string]GlobalSecondaryIndex, len(source.GlobalSecondaryIndexes))
	for i := range source.GlobalSecondaryIndexes {
		recorded[source.GlobalSecondaryIndexes[i].IndexName] = source.GlobalSecondaryIndexes[i]
	}

	selected := selectedGlobalIndexes(source, req)

	var indexes []GlobalSecondaryIndex

	seen := make(map[string]struct{}, len(selected))

	for _, sel := range selected {
		if _, dup := seen[sel.name]; dup {
			return nil, duplicateIndexName(sel.name)
		}

		seen[sel.name] = struct{}{}

		rec, ok := recorded[sel.name]
		if !ok {
			return nil, newValidationException(fmt.Sprintf(
				"One or more parameter values were invalid: the backup records no global secondary index named %s",
				sel.name))
		}

		index := GlobalSecondaryIndex{
			IndexName:  rec.IndexName,
			KeySchema:  cloneSlice(rec.KeySchema),
			Projection: cloneProjection(rec.Projection),
		}

		if billingMode == billingModePayPerRequest {
			if err := rejectIndexThroughput(sel.name, sel.restated); err != nil {
				return nil, err
			}

			indexes = append(indexes, index)

			continue
		}

		throughput, err := restoredIndexThroughput(&rec, sel.restated, tableThroughput)
		if err != nil {
			return nil, err
		}

		index.ProvisionedThroughput = throughput
		indexes = append(indexes, index)
	}

	return indexes, nil
}

// globalIndexSelection names a global secondary index a restore keeps and the
// throughput the request restated for it, if any.
type globalIndexSelection struct {
	name     string
	restated *ProvisionedThroughput
}

// selectedGlobalIndexes lists the indexes a restore keeps: every recorded one
// without an override, otherwise exactly the ones the override names.
func selectedGlobalIndexes(source *Table, req *RestoreTableFromBackupRequest) []globalIndexSelection {
	var selected []globalIndexSelection

	if req.GlobalSecondaryIndexOverride == nil {
		for i := range source.GlobalSecondaryIndexes {
			selected = append(selected, globalIndexSelection{name: source.GlobalSecondaryIndexes[i].IndexName})
		}

		return selected
	}

	for i := range req.GlobalSecondaryIndexOverride {
		override := &req.GlobalSecondaryIndexOverride[i]
		selected = append(selected, globalIndexSelection{name: override.IndexName, restated: override.ProvisionedThroughput})
	}

	return selected
}

// rejectIndexThroughput refuses throughput restated for an index of an
// on-demand table, which has none.
func rejectIndexThroughput(indexName string, restated *ProvisionedThroughput) error {
	if restated == nil {
		return nil
	}

	return newValidationException(fmt.Sprintf(
		"One or more parameter values were invalid: ProvisionedThroughput should not be specified "+
			"for index: %s when BillingMode is PAY_PER_REQUEST", indexName))
}

// restoredIndexThroughput resolves the provisioned throughput of a restored
// global secondary index of a provisioned table: the restated pair wins over
// the recorded one, which wins over the table's own.
func restoredIndexThroughput(
	recorded *GlobalSecondaryIndex, restated, tableThroughput *ProvisionedThroughput,
) (*ProvisionedThroughput, error) {
	throughput := clonePtr(restated)
	if throughput == nil {
		throughput = clonePtr(recorded.ProvisionedThroughput)
	}

	if throughput == nil {
		throughput = clonePtr(tableThroughput)
	}

	if err := validateThroughput(throughput); err != nil {
		return nil, err
	}

	return throughput, nil
}

// restoredLocalIndexes selects the backup's local secondary indexes a restore
// keeps, by the same rule as restoredGlobalIndexes.
func restoredLocalIndexes(source *Table, req *RestoreTableFromBackupRequest) ([]LocalSecondaryIndex, error) {
	recorded := make(map[string]LocalSecondaryIndex, len(source.LocalSecondaryIndexes))
	for i := range source.LocalSecondaryIndexes {
		recorded[source.LocalSecondaryIndexes[i].IndexName] = source.LocalSecondaryIndexes[i]
	}

	var names []string

	if req.LocalSecondaryIndexOverride == nil {
		for i := range source.LocalSecondaryIndexes {
			names = append(names, source.LocalSecondaryIndexes[i].IndexName)
		}
	} else {
		for i := range req.LocalSecondaryIndexOverride {
			names = append(names, req.LocalSecondaryIndexOverride[i].IndexName)
		}
	}

	var indexes []LocalSecondaryIndex

	seen := make(map[string]struct{}, len(names))

	for _, name := range names {
		if _, dup := seen[name]; dup {
			return nil, duplicateIndexName(name)
		}

		seen[name] = struct{}{}

		rec, ok := recorded[name]
		if !ok {
			return nil, newValidationException(fmt.Sprintf(
				"One or more parameter values were invalid: the backup records no local secondary index named %s",
				name))
		}

		indexes = append(indexes, LocalSecondaryIndex{
			IndexName:  rec.IndexName,
			KeySchema:  cloneSlice(rec.KeySchema),
			Projection: cloneProjection(rec.Projection),
		})
	}

	return indexes, nil
}

// backupFilter holds the validated selection criteria of a ListBackups request.
type backupFilter struct {
	tableName  string
	backupType string
	lower      *time.Time
	upper      *time.Time
	limit      int
}

func newBackupFilter(req *ListBackupsRequest) (*backupFilter, error) {
	filter := &backupFilter{
		tableName:  resolveTableName(req.TableName),
		backupType: req.BackupType,
		limit:      maxListBackupsLimit,
	}

	switch filter.backupType {
	case "":
		filter.backupType = backupTypeUser
	case backupTypeUser, backupTypeSystem, backupTypeAWSBackup, backupTypeAll:
	default:
		return nil, newValidationException("1 validation error detected: " +
			fmt.Sprintf(invalidBackupType, filter.backupType))
	}

	if req.Limit != nil {
		if *req.Limit < 1 || *req.Limit > maxListBackupsLimit {
			return nil, newValidationException(fmt.Sprintf(
				"1 validation error detected: Value '%d' at 'limit' failed to satisfy constraint: "+
					"Member must have value between 1 and %d", *req.Limit, maxListBackupsLimit))
		}

		filter.limit = *req.Limit
	}

	if req.ExclusiveStartBackupArn != "" {
		if err := validateBackupARNLength(req.ExclusiveStartBackupArn, "exclusiveStartBackupArn"); err != nil {
			return nil, err
		}
	}

	filter.lower = timeFromEpoch(req.TimeRangeLowerBound)
	filter.upper = timeFromEpoch(req.TimeRangeUpperBound)

	if filter.lower != nil && filter.upper != nil && filter.lower.After(*filter.upper) {
		return nil, newValidationException(
			"One or more parameter values were invalid: Time range lower bound must be less than or equal to upper bound")
	}

	return filter, nil
}

// matches reports whether a backup is selected by the filter.
//
// The time range is inclusive at the lower bound and exclusive at the upper
// one, as the ListBackups documentation states.
func (f *backupFilter) matches(backup *Backup) bool {
	if f.tableName != "" && backup.Source.Name != f.tableName {
		return false
	}

	if f.backupType != backupTypeAll && f.backupType != backup.Type {
		return false
	}

	if f.lower != nil && backup.CreatedAt.Before(*f.lower) {
		return false
	}

	if f.upper != nil && !backup.CreatedAt.Before(*f.upper) {
		return false
	}

	return true
}

// details projects a backup into BackupDetails with the given status.
func (b *Backup) details(status string) BackupDetails {
	return BackupDetails{
		BackupArn:              b.ARN,
		BackupName:             b.Name,
		BackupSizeBytes:        b.SizeBytes,
		BackupStatus:           status,
		BackupType:             b.Type,
		BackupCreationDateTime: epochSeconds(b.CreatedAt),
	}
}

// summary projects a backup into the BackupSummary ListBackups reports.
func (b *Backup) summary(status string) BackupSummary {
	return BackupSummary{
		TableName:              b.Source.Name,
		TableID:                b.Source.TableID,
		TableArn:               b.Source.TableARN,
		BackupArn:              b.ARN,
		BackupName:             b.Name,
		BackupCreationDateTime: epochSeconds(b.CreatedAt),
		BackupStatus:           status,
		BackupType:             b.Type,
		BackupSizeBytes:        b.SizeBytes,
	}
}

// describe projects a backup into BackupDescription with the given status.
func (b *Backup) describe(status string) BackupDescription {
	source := b.Source

	details := SourceTableDetails{
		TableName:             source.Name,
		TableID:               source.TableID,
		TableArn:              source.TableARN,
		TableSizeBytes:        source.TableSizeBytes,
		KeySchema:             cloneSlice(source.KeySchema),
		TableCreationDateTime: epochSeconds(source.CreationDateTime),
		ItemCount:             source.ItemCount,
		BillingMode:           sourceBillingMode(source),
	}

	if source.ProvisionedThroughput != nil {
		details.ProvisionedThroughput = *source.ProvisionedThroughput
	}

	features := SourceTableFeatureDetails{
		TimeToLiveDescription: &TimeToLiveDescription{TimeToLiveStatus: ttlStatusDisabled},
	}

	if source.TTLEnabled {
		features.TimeToLiveDescription = &TimeToLiveDescription{
			AttributeName:    source.TTLAttributeName,
			TimeToLiveStatus: ttlStatusEnabled,
		}
	}

	if source.StreamEnabled {
		features.StreamDescription = &StreamSpecification{
			StreamEnabled:  true,
			StreamViewType: source.StreamViewType,
		}
	}

	for i := range source.GlobalSecondaryIndexes {
		gsi := &source.GlobalSecondaryIndexes[i]
		features.GlobalSecondaryIndexes = append(features.GlobalSecondaryIndexes, GlobalSecondaryIndexInfo{
			IndexName:             gsi.IndexName,
			KeySchema:             cloneSlice(gsi.KeySchema),
			Projection:            cloneProjection(gsi.Projection),
			ProvisionedThroughput: clonePtr(gsi.ProvisionedThroughput),
		})
	}

	for i := range source.LocalSecondaryIndexes {
		lsi := &source.LocalSecondaryIndexes[i]
		features.LocalSecondaryIndexes = append(features.LocalSecondaryIndexes, LocalSecondaryIndexInfo{
			IndexName:  lsi.IndexName,
			KeySchema:  cloneSlice(lsi.KeySchema),
			Projection: cloneProjection(lsi.Projection),
		})
	}

	return BackupDescription{
		BackupDetails:             b.details(status),
		SourceTableDetails:        details,
		SourceTableFeatureDetails: features,
	}
}

// restoreSummary projects the restore a table was created by, or nil for a
// table that was not restored. A restore completes before the call returns, so
// RestoreInProgress is always false.
func restoreSummary(restore *TableRestore) *RestoreSummary {
	if restore == nil {
		return nil
	}

	return &RestoreSummary{
		SourceBackupArn: restore.SourceBackupArn,
		SourceTableArn:  restore.SourceTableArn,
		RestoreDateTime: epochSeconds(restore.RestoreDateTime),
	}
}

// newBackupARN mints a BackupArn:
// <table ARN>/backup/<zero-padded epoch millis>-<8 hex>.
//
// The fixed-width instant makes ascending ARN order match request order within
// a table, which is what the ExclusiveStartBackupArn cursor pages through.
func newBackupARN(tableARN string, requestedAt time.Time) string {
	suffix := strings.ReplaceAll(uuid.NewString(), "-", "")[:backupSuffixLength]

	return fmt.Sprintf("%s/backup/%014d-%s", tableARN, requestedAt.UnixMilli(), suffix)
}

func backupNotFound(backupArn string) *TableError {
	return &TableError{Code: errCodeBackupNotFound, Message: "Backup not found: " + backupArn}
}

func duplicateIndexName(name string) *TableError {
	return newValidationException("One or more parameter values were invalid: Duplicate index name: " + name)
}

// validateName holds a BackupName or table name to the 3..255 length and
// character set DynamoDB allows.
func validateName(field, value string) *TableError {
	if len(value) < nameMinLength {
		return newValidationException(fmt.Sprintf(
			"1 validation error detected: Value '%s' at '%s' failed to satisfy constraint: "+
				"Member must have length greater than or equal to %d", value, field, nameMinLength))
	}

	if len(value) > nameMaxLength {
		return newValidationException(fmt.Sprintf(
			"1 validation error detected: Value at '%s' failed to satisfy constraint: "+
				"Member must have length less than or equal to %d", field, nameMaxLength))
	}

	if !namePattern.MatchString(value) {
		return newValidationException(fmt.Sprintf(
			"1 validation error detected: Value '%s' at '%s' failed to satisfy constraint: "+
				"Member must satisfy regular expression pattern: %s", value, field, namePatternText))
	}

	return nil
}

func validateBackupARNLength(arn, field string) *TableError {
	if len(arn) < backupARNMinLength {
		return newValidationException(fmt.Sprintf(
			"1 validation error detected: Value '%s' at '%s' failed to satisfy constraint: "+
				"Member must have length greater than or equal to %d", arn, field, backupARNMinLength))
	}

	if len(arn) > backupARNMaxLength {
		return newValidationException(fmt.Sprintf(
			"1 validation error detected: Value at '%s' failed to satisfy constraint: "+
				"Member must have length less than or equal to %d", field, backupARNMaxLength))
	}

	return nil
}

// validateBackupARN rejects a value that is not shaped like a backup ARN, so
// only a well-formed ARN reaches the catalogue lookup.
func validateBackupARN(arn string) *TableError {
	if err := validateBackupARNLength(arn, "backupArn"); err != nil {
		return err
	}

	if !backupARNPattern.MatchString(arn) {
		return newValidationException(invalidBackupARN)
	}

	return nil
}

func validateThroughput(throughput *ProvisionedThroughput) *TableError {
	if throughput == nil || throughput.ReadCapacityUnits < 1 || throughput.WriteCapacityUnits < 1 {
		return newValidationException(
			"One or more parameter values were invalid: ReadCapacityUnits and WriteCapacityUnits must both be " +
				"at least 1")
	}

	return nil
}

// sourceBillingMode reports the billing mode of a table, treating tables
// persisted without one as PROVISIONED, the CreateTable default.
func sourceBillingMode(table *Table) string {
	if table.BillingMode == "" {
		return billingModeProvisioned
	}

	return table.BillingMode
}

// resolveTableName accepts a table name or a table ARN, as the backup
// operations' TableName members do, and returns the table name.
func resolveTableName(nameOrARN string) string {
	if !strings.HasPrefix(nameOrARN, "arn:") {
		return nameOrARN
	}

	fields := strings.SplitN(nameOrARN, ":", arnFieldCount)
	if len(fields) != arnFieldCount {
		return nameOrARN
	}

	name, ok := strings.CutPrefix(fields[arnFieldCount-1], "table/")
	if !ok {
		return nameOrARN
	}

	name, _, _ = strings.Cut(name, "/")

	return name
}

// epochSeconds converts a time to the fractional epoch seconds DynamoDB's JSON
// protocol carries timestamps as.
func epochSeconds(t time.Time) float64 {
	return float64(t.UnixMilli()) / millisPerSecond
}

// timeFromEpoch converts a request's epoch-seconds timestamp to a time at
// millisecond precision, the precision backups are stored at.
func timeFromEpoch(seconds *float64) *time.Time {
	if seconds == nil {
		return nil
	}

	t := time.UnixMilli(int64(math.Round(*seconds * millisPerSecond)))

	return &t
}

// cloneTable deep-copies a table so a backup is unaffected by later changes
// to the table it was taken from.
func cloneTable(table *Table) *Table {
	c := *table

	c.KeySchema = cloneSlice(table.KeySchema)
	c.AttributeDefinitions = cloneSlice(table.AttributeDefinitions)
	c.ProvisionedThroughput = clonePtr(table.ProvisionedThroughput)
	c.WarmThroughput = clonePtr(table.WarmThroughput)
	c.Restore = clonePtr(table.Restore)
	c.PITR = clonePtr(table.PITR)

	if table.GlobalSecondaryIndexes != nil {
		c.GlobalSecondaryIndexes = make([]GlobalSecondaryIndex, len(table.GlobalSecondaryIndexes))

		for i := range table.GlobalSecondaryIndexes {
			gsi := table.GlobalSecondaryIndexes[i]
			gsi.KeySchema = cloneSlice(gsi.KeySchema)
			gsi.Projection = cloneProjection(gsi.Projection)
			gsi.ProvisionedThroughput = clonePtr(gsi.ProvisionedThroughput)
			c.GlobalSecondaryIndexes[i] = gsi
		}
	}

	if table.LocalSecondaryIndexes != nil {
		c.LocalSecondaryIndexes = make([]LocalSecondaryIndex, len(table.LocalSecondaryIndexes))

		for i := range table.LocalSecondaryIndexes {
			lsi := table.LocalSecondaryIndexes[i]
			lsi.KeySchema = cloneSlice(lsi.KeySchema)
			lsi.Projection = cloneProjection(lsi.Projection)
			c.LocalSecondaryIndexes[i] = lsi
		}
	}

	return &c
}

func cloneProjection(p Projection) Projection {
	p.NonKeyAttributes = cloneSlice(p.NonKeyAttributes)

	return p
}
