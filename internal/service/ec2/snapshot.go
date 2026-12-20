package ec2

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"time"

	"github.com/sivchari/kumo/internal/service"
)

// EBS snapshot constants.
const (
	snapshotIDPrefix = "snap-"

	snapshotStatePending   = "pending"
	snapshotStateCompleted = "completed"

	snapshotProgressPending   = "0%"
	snapshotProgressCompleted = "100%"

	storageTierStandard = "standard"

	errCodeInvalidSnapshotNotFound    = "InvalidSnapshot.NotFound"
	errCodeInvalidSnapshotIDMalformed = "InvalidSnapshotID.Malformed"
)

// clone returns a deep copy of the snapshot.
func (s *Snapshot) clone() *Snapshot {
	out := *s

	out.Tags = slices.Clone(s.Tags)

	return &out
}

func snapshotNotFound(id string) error {
	return &Error{
		Code:    errCodeInvalidSnapshotNotFound,
		Message: fmt.Sprintf("The snapshot '%s' does not exist.", id),
	}
}

// checkSnapshotID rejects an ID that is not shaped like a snapshot ID, which
// AWS answers before it looks the snapshot up.
func checkSnapshotID(id string) error {
	if !hasResourceIDShape(id, snapshotIDPrefix) {
		return &Error{
			Code:    errCodeInvalidSnapshotIDMalformed,
			Message: fmt.Sprintf("Value (%s) for parameter snapshotId is invalid. Expected: 'snap-...'.", id),
		}
	}

	return nil
}

// snapshotLocked returns the snapshot with the ID. The caller must hold the lock.
func (m *MemoryStorage) snapshotLocked(id string) (*Snapshot, error) {
	if err := checkSnapshotID(id); err != nil {
		return nil, err
	}

	snap, ok := m.Snapshots[id]
	if !ok {
		return nil, snapshotNotFound(id)
	}

	return snap, nil
}

// CreateSnapshot snapshots a volume. The snapshot is complete as soon as the
// call returns; the handler reports the pending state AWS returns first.
func (m *MemoryStorage) CreateSnapshot(_ context.Context, req *CreateSnapshotRequest) (*Snapshot, error) {
	if err := checkVolumeID(req.VolumeID); err != nil {
		return nil, err
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	vol, ok := m.Volumes[req.VolumeID]
	if !ok {
		return nil, volumeNotFound(req.VolumeID)
	}

	snap := &Snapshot{
		SnapshotID:  newResourceID(snapshotIDPrefix),
		VolumeID:    vol.VolumeID,
		State:       snapshotStateCompleted,
		OwnerID:     service.AccountID(),
		Description: req.Description,
		KmsKeyID:    vol.KmsKeyID,
		VolumeSize:  vol.Size,
		Encrypted:   vol.Encrypted,
		StartTime:   time.Now(),
		Tags:        slices.Clone(req.Tags),
	}

	m.Snapshots[snap.SnapshotID] = snap

	m.saveLocked()

	return snap.clone(), nil
}

// DeleteSnapshot deletes a snapshot. Volumes created from it are unaffected.
func (m *MemoryStorage) DeleteSnapshot(_ context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if _, err := m.snapshotLocked(id); err != nil {
		return err
	}

	delete(m.Snapshots, id)

	m.saveLocked()

	return nil
}

// DescribeSnapshots describes the snapshots of the account in ID order. The
// account owns every snapshot kumo holds, so Owner "self" or its account ID
// selects them all and any other owner selects none; RestorableBy selects the
// same way, with "all" naming the public snapshots kumo has none of. A
// snapshot ID the account does not hold fails the whole request.
func (m *MemoryStorage) DescribeSnapshots(_ context.Context, req *DescribeSnapshotsRequest) ([]*Snapshot, error) {
	for _, id := range req.SnapshotIDs {
		if err := checkSnapshotID(id); err != nil {
			return nil, err
		}
	}

	m.mu.RLock()
	defer m.mu.RUnlock()

	for _, id := range req.SnapshotIDs {
		if _, ok := m.Snapshots[id]; !ok {
			return nil, snapshotNotFound(id)
		}
	}

	if !selectsAccount(req.Owners) || !selectsAccount(req.RestorableBy) {
		return []*Snapshot{}, nil
	}

	out := make([]*Snapshot, 0, len(m.Snapshots))

	for id, s := range m.Snapshots {
		if len(req.SnapshotIDs) == 0 || slices.Contains(req.SnapshotIDs, id) {
			out = append(out, s.clone())
		}
	}

	sort.Slice(out, func(i, j int) bool { return out[i].SnapshotID < out[j].SnapshotID })

	return out, nil
}

// selectsAccount reports whether a list of Owner or RestorableBy values that
// the request gave includes the account. An empty list names no restriction.
func selectsAccount(values []string) bool {
	if len(values) == 0 {
		return true
	}

	return slices.Contains(values, ownerSelf) || slices.Contains(values, service.AccountID())
}

// snapshotFilters are the DescribeSnapshots filters kumo evaluates, each
// mapped to the values a snapshot holds for it.
var snapshotFilters = map[string]func(*Snapshot) []string{
	"snapshot-id":         func(s *Snapshot) []string { return []string{s.SnapshotID} },
	"volume-id":           func(s *Snapshot) []string { return []string{s.VolumeID} },
	filterNameStatus:      func(s *Snapshot) []string { return []string{s.State} },
	filterNameOwnerID:     func(s *Snapshot) []string { return []string{s.OwnerID} },
	filterNameDescription: func(s *Snapshot) []string { return []string{s.Description} },
	"volume-size":         func(s *Snapshot) []string { return []string{fmt.Sprint(s.VolumeSize)} },
	"encrypted":           func(s *Snapshot) []string { return []string{boolString(s.Encrypted)} },
	"progress":            func(*Snapshot) []string { return []string{snapshotProgressCompleted} },
	"start-time":          func(s *Snapshot) []string { return []string{formatEC2Time(s.StartTime)} },
	"storage-tier":        func(*Snapshot) []string { return []string{storageTierStandard} },
	filterNameOwnerAlias:  func(*Snapshot) []string { return nil },
}

// filterSnapshots returns the snapshots that satisfy every filter, keeping
// their order. An unknown filter name is an error, as in AWS.
func filterSnapshots(snaps []*Snapshot, filters map[string][]string) ([]*Snapshot, error) {
	if err := validateTaggedFilterNames(filters, filterNamesOf(snapshotFilters, "tag-key", "tag-value")...); err != nil {
		return nil, err
	}

	if len(filters) == 0 {
		return snaps, nil
	}

	out := make([]*Snapshot, 0, len(snaps))

	for _, s := range snaps {
		if matchFilterValues(filters, func(name string) []string {
			if get, ok := snapshotFilters[name]; ok {
				return get(s)
			}

			return tagFilterValues(s.Tags, name)
		}) {
			out = append(out, s)
		}
	}

	return out, nil
}

// formatEC2Time formats a time as the EC2 wire timestamp.
func formatEC2Time(t time.Time) string {
	return t.UTC().Format(ec2TimeLayout)
}

// ec2TimeLayout is the timestamp layout of the EC2 XML responses.
const ec2TimeLayout = "2006-01-02T15:04:05.000Z"
