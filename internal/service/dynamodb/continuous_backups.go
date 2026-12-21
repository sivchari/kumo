package dynamodb

import (
	"context"
	"fmt"
	"time"
)

const (
	// continuousBackupsEnabled is the status AWS reports for every table:
	// continuous backups are enabled when a table is created.
	continuousBackupsEnabled = "ENABLED"

	pitrStatusEnabled  = "ENABLED"
	pitrStatusDisabled = "DISABLED"

	// pitrDefaultPeriodDays is the recovery period AWS applies when the request
	// names none.
	pitrDefaultPeriodDays = 35
	pitrMinPeriodDays     = 1
	pitrMaxPeriodDays     = 35

	hoursPerDay = 24
)

// DescribeContinuousBackups reports the continuous backups and point in time
// recovery status of a table.
func (m *MemoryStorage) DescribeContinuousBackups(_ context.Context, tableName string) (*ContinuousBackupsDescription, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	td, exists := m.Tables[resolveTableName(tableName)]
	if !exists {
		return nil, &TableError{
			Code:    errCodeTableNotFound,
			Message: "Table not found: " + tableName,
		}
	}

	return continuousBackupsDescription(td.Table, time.Now()), nil
}

// UpdateContinuousBackups enables or disables point in time recovery on a table.
//
// Re-enabling a table that already has it only changes the recovery period, so
// the start of the restorable window is kept.
func (m *MemoryStorage) UpdateContinuousBackups(_ context.Context, req *UpdateContinuousBackupsRequest) (*ContinuousBackupsDescription, error) {
	spec := req.PointInTimeRecoverySpecification
	if spec == nil || spec.PointInTimeRecoveryEnabled == nil {
		return nil, newValidationException("PointInTimeRecoverySpecification.PointInTimeRecoveryEnabled is required")
	}

	period := pitrDefaultPeriodDays

	if spec.RecoveryPeriodInDays != nil {
		period = *spec.RecoveryPeriodInDays
		if period < pitrMinPeriodDays || period > pitrMaxPeriodDays {
			return nil, newValidationException(fmt.Sprintf(
				"1 validation error detected: Value '%d' at 'pointInTimeRecoverySpecification.recoveryPeriodInDays' "+
					"failed to satisfy constraint: Member must have value between %d and %d",
				period, pitrMinPeriodDays, pitrMaxPeriodDays))
		}
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	td, exists := m.Tables[resolveTableName(req.TableName)]
	if !exists {
		return nil, &TableError{
			Code:    errCodeTableNotFound,
			Message: "Table not found: " + req.TableName,
		}
	}

	now := time.Now()

	switch {
	case !*spec.PointInTimeRecoveryEnabled:
		td.Table.PITR = nil
	case td.Table.PITR == nil:
		td.Table.PITR = &PointInTimeRecovery{EnabledAt: now, PeriodDays: period}
	default:
		td.Table.PITR.PeriodDays = period
	}

	m.saveLocked()

	return continuousBackupsDescription(td.Table, now), nil
}

// continuousBackupsDescription describes the continuous backups of a table at
// the given instant.
//
// The latest restorable time is the instant itself: kumo has no replication
// lag to subtract.
func continuousBackupsDescription(table *Table, now time.Time) *ContinuousBackupsDescription {
	desc := &ContinuousBackupsDescription{
		ContinuousBackupsStatus: continuousBackupsEnabled,
		PointInTimeRecoveryDescription: PointInTimeRecoveryDescription{
			PointInTimeRecoveryStatus: pitrStatusDisabled,
		},
	}

	if table.PITR == nil {
		return desc
	}

	earliest := pitrWindowStart(table.PITR, now)
	latest := epochSeconds(now)
	earliestSeconds := epochSeconds(earliest)
	period := table.PITR.PeriodDays

	desc.PointInTimeRecoveryDescription = PointInTimeRecoveryDescription{
		PointInTimeRecoveryStatus:  pitrStatusEnabled,
		RecoveryPeriodInDays:       &period,
		EarliestRestorableDateTime: &earliestSeconds,
		LatestRestorableDateTime:   &latest,
	}

	return desc
}

// pitrWindowStart is the earliest instant a point in time recovery can reach
// at now: when recovery was enabled, or the start of the recovery period if
// that is later.
func pitrWindowStart(pitr *PointInTimeRecovery, now time.Time) time.Time {
	periodStart := now.Add(-time.Duration(pitr.PeriodDays) * hoursPerDay * time.Hour)

	if pitr.EnabledAt.After(periodStart) {
		return pitr.EnabledAt
	}

	return periodStart
}
