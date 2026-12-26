package rds

import (
	"cmp"
	"context"
	"encoding/xml"
	"fmt"
	"net/http"
	"slices"

	"github.com/google/uuid"

	"github.com/sivchari/kumo/internal/service/rdsapi"
)

// DescribeDBSnapshots returns the DB snapshot identifier names, or every DB
// snapshot in the order of their identifiers if it is empty.
func (m *MemoryStorage) DescribeDBSnapshots(_ context.Context, identifier string) ([]DBSnapshot, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	if identifier != "" {
		identifier = storedIdentifier(m.Snapshots, identifier)

		snapshot, exists := m.Snapshots[identifier]
		if !exists {
			return nil, &Error{
				Code:    errDBSnapshotNotFound,
				Message: fmt.Sprintf("DB snapshot not found: %s", identifier),
			}
		}

		return []DBSnapshot{*cloneSnapshot(snapshot)}, nil
	}

	snapshots := make([]DBSnapshot, 0, len(m.Snapshots))
	for _, snapshot := range m.Snapshots {
		snapshots = append(snapshots, *cloneSnapshot(snapshot))
	}

	slices.SortFunc(snapshots, func(a, b DBSnapshot) int {
		return cmp.Compare(a.DBSnapshotIdentifier, b.DBSnapshotIdentifier)
	})

	return snapshots, nil
}

// DeleteDBClusterSnapshot deletes a DB cluster snapshot.
func (m *MemoryStorage) DeleteDBClusterSnapshot(_ context.Context, identifier string) (*DBClusterSnapshot, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	snapshot, err := m.ClusterSnapshots.Delete(storedIdentifier(m.ClusterSnapshots, identifier))
	if err != nil {
		return nil, fmt.Errorf("failed to delete the DB cluster snapshot: %w", err)
	}

	m.saveLocked()

	return snapshot, nil
}

// DescribeDBClusterSnapshots is DescribeDBSnapshots for DB cluster snapshots.
func (m *MemoryStorage) DescribeDBClusterSnapshots(_ context.Context, identifier string) ([]DBClusterSnapshot, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	snapshots, err := m.ClusterSnapshots.Describe(storedIdentifier(m.ClusterSnapshots, identifier))
	if err != nil {
		return nil, fmt.Errorf("failed to describe DB cluster snapshots: %w", err)
	}

	return snapshots, nil
}

// DescribeDBSnapshots handles the DescribeDBSnapshots action. It also lists the
// snapshots of instances that are gone, such as their final snapshots.
func (s *Service) DescribeDBSnapshots(w http.ResponseWriter, r *http.Request) {
	var req DescribeDBSnapshotsInput
	if err := readQueryRequest(r, &req); err != nil {
		writeError(w, errInvalidParameterValue, "Failed to parse request body", http.StatusBadRequest)

		return
	}

	filters, filterErr := rdsapi.SnapshotFilters(r.Form)
	maxRecords, maxErr := resolveMaxRecords(req.MaxRecords)

	if err := cmp.Or(filterErr, maxErr); err != nil {
		handleError(w, err)

		return
	}

	snapshots, err := s.storage.DescribeDBSnapshots(r.Context(), req.DBSnapshotIdentifier)
	if err != nil {
		handleError(w, err)

		return
	}

	snapshots = slices.DeleteFunc(snapshots, func(snapshot DBSnapshot) bool {
		return !matchesIdentifier(req.DBInstanceIdentifier, snapshot.DBInstanceIdentifier) ||
			!matchesParam(req.DbiResourceID, snapshot.DbiResourceID) ||
			!matchesParam(req.SnapshotType, snapshot.SnapshotType) ||
			!filters.Match(snapshotFilterTarget(&snapshot))
	})

	page, marker, err := pageByName(snapshots, func(s DBSnapshot) string { return s.DBSnapshotIdentifier }, maxRecords, req.Marker)
	if err != nil {
		handleError(w, err)

		return
	}

	items := make([]XMLDBSnapshot, 0, len(page))
	for i := range page {
		items = append(items, convertToXMLDBSnapshot(&page[i]))
	}

	writeXMLResponse(w, XMLDescribeDBSnapshotsResponse{
		Xmlns:       rdsXMLNS,
		DBSnapshots: XMLDBSnapshots{Items: items},
		Marker:      marker,
		RequestID:   uuid.New().String(),
	})
}

// DescribeDBClusterSnapshots handles the DescribeDBClusterSnapshots action.
func (s *Service) DescribeDBClusterSnapshots(w http.ResponseWriter, r *http.Request) {
	s.clusterSnapshotCall(w, r, rdsapi.DescribeClusterSnapshots)
}

// DeleteDBClusterSnapshot handles the DeleteDBClusterSnapshot action.
func (s *Service) DeleteDBClusterSnapshot(w http.ResponseWriter, r *http.Request) {
	s.clusterSnapshotCall(w, r, rdsapi.DeleteClusterSnapshot)
}

func (s *Service) clusterSnapshotCall(w http.ResponseWriter, r *http.Request, call rdsapi.ClusterSnapshotCall) {
	response, err := call(r, s.storage, rdsXMLNS)
	if err != nil {
		handleError(w, err)

		return
	}

	writeXMLResponse(w, response)
}

// matchesParam reports whether value passes the request parameter want, which
// selects every value if it is empty.
func matchesParam(want, value string) bool {
	return want == "" || want == value
}

func snapshotFilterTarget(snapshot *DBSnapshot) *rdsapi.FilterTarget {
	return &rdsapi.FilterTarget{
		// The db-instance-id filter takes the ARN of the instance.
		ARN:          rdsapi.ARN(defaultRegion, arnTypeInstance, snapshot.DBInstanceIdentifier),
		ID:           snapshot.DBInstanceIdentifier,
		Engine:       snapshot.Engine,
		ResourceID:   snapshot.DbiResourceID,
		SnapshotID:   snapshot.DBSnapshotIdentifier,
		SnapshotType: snapshot.SnapshotType,
	}
}

// XMLDescribeDBSnapshotsResponse is the XML response for DescribeDBSnapshots.
type XMLDescribeDBSnapshotsResponse struct {
	XMLName     xml.Name       `xml:"DescribeDBSnapshotsResponse"`
	Xmlns       string         `xml:"xmlns,attr"`
	DBSnapshots XMLDBSnapshots `xml:"DescribeDBSnapshotsResult>DBSnapshots"`
	Marker      string         `xml:"DescribeDBSnapshotsResult>Marker,omitempty"`
	RequestID   string         `xml:"ResponseMetadata>RequestId"`
}

// XMLDBSnapshots is a list of XML DB snapshots.
type XMLDBSnapshots struct {
	Items []XMLDBSnapshot `xml:"DBSnapshot"`
}
