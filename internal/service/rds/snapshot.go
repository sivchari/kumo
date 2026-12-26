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

	identifier = storedIdentifier(m.ClusterSnapshots, identifier)

	snapshot, exists := m.ClusterSnapshots[identifier]
	if !exists {
		return nil, clusterSnapshotNotFoundError(identifier)
	}

	delete(m.ClusterSnapshots, identifier)

	m.saveLocked()

	return cloneClusterSnapshot(snapshot), nil
}

// DescribeDBClusterSnapshots is DescribeDBSnapshots for DB cluster snapshots.
func (m *MemoryStorage) DescribeDBClusterSnapshots(_ context.Context, identifier string) ([]DBClusterSnapshot, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	if identifier != "" {
		identifier = storedIdentifier(m.ClusterSnapshots, identifier)

		snapshot, exists := m.ClusterSnapshots[identifier]
		if !exists {
			return nil, clusterSnapshotNotFoundError(identifier)
		}

		return []DBClusterSnapshot{*cloneClusterSnapshot(snapshot)}, nil
	}

	snapshots := make([]DBClusterSnapshot, 0, len(m.ClusterSnapshots))
	for _, snapshot := range m.ClusterSnapshots {
		snapshots = append(snapshots, *cloneClusterSnapshot(snapshot))
	}

	slices.SortFunc(snapshots, func(a, b DBClusterSnapshot) int {
		return cmp.Compare(a.DBClusterSnapshotIdentifier, b.DBClusterSnapshotIdentifier)
	})

	return snapshots, nil
}

func cloneClusterSnapshot(snapshot *DBClusterSnapshot) *DBClusterSnapshot {
	clone := *snapshot
	clone.Tags = slices.Clone(snapshot.Tags)
	clone.AvailabilityZones = slices.Clone(snapshot.AvailabilityZones)

	return &clone
}

func clusterSnapshotNotFoundError(identifier string) error {
	return &Error{
		Code:    errDBClusterSnapshotNotFound,
		Message: fmt.Sprintf("DB cluster snapshot not found: %s", identifier),
	}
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
	var req DescribeDBClusterSnapshotsInput
	if err := readQueryRequest(r, &req); err != nil {
		writeError(w, errInvalidParameterValue, "Failed to parse request body", http.StatusBadRequest)

		return
	}

	if req.DBClusterIdentifier != "" && req.DBClusterSnapshotIdentifier != "" {
		writeError(w, errInvalidParameterCombination,
			"DBClusterIdentifier and DBClusterSnapshotIdentifier can not be specified together.", http.StatusBadRequest)

		return
	}

	filters, filterErr := rdsapi.ClusterSnapshotFilters(r.Form)
	maxRecords, maxErr := resolveMaxRecords(req.MaxRecords)

	if err := cmp.Or(filterErr, maxErr); err != nil {
		handleError(w, err)

		return
	}

	snapshots, err := s.storage.DescribeDBClusterSnapshots(r.Context(), req.DBClusterSnapshotIdentifier)
	if err != nil {
		handleError(w, err)

		return
	}

	snapshots = slices.DeleteFunc(snapshots, func(snapshot DBClusterSnapshot) bool {
		// kumo gives DB clusters no resource ID, so none matches one.
		return !matchesParam(req.DbClusterResourceID, "") ||
			!matchesIdentifier(req.DBClusterIdentifier, snapshot.DBClusterIdentifier) ||
			!matchesParam(req.SnapshotType, snapshot.SnapshotType) ||
			!filters.Match(clusterSnapshotFilterTarget(&snapshot))
	})

	nameOf := func(s DBClusterSnapshot) string { return s.DBClusterSnapshotIdentifier }

	page, marker, err := pageByName(snapshots, nameOf, maxRecords, req.Marker)
	if err != nil {
		handleError(w, err)

		return
	}

	items := make([]XMLDBClusterSnapshot, 0, len(page))
	for i := range page {
		items = append(items, convertToXMLDBClusterSnapshot(&page[i]))
	}

	writeXMLResponse(w, XMLDescribeDBClusterSnapshotsResponse{
		Xmlns:              rdsXMLNS,
		DBClusterSnapshots: XMLDBClusterSnapshots{Items: items},
		Marker:             marker,
		RequestID:          uuid.New().String(),
	})
}

// DeleteDBClusterSnapshot handles the DeleteDBClusterSnapshot action.
func (s *Service) DeleteDBClusterSnapshot(w http.ResponseWriter, r *http.Request) {
	var req DeleteDBClusterSnapshotInput
	if err := readQueryRequest(r, &req); err != nil {
		writeError(w, errInvalidParameterValue, "Failed to parse request body", http.StatusBadRequest)

		return
	}

	if req.DBClusterSnapshotIdentifier == "" {
		missingParameter(w, "DBClusterSnapshotIdentifier")

		return
	}

	snapshot, err := s.storage.DeleteDBClusterSnapshot(r.Context(), req.DBClusterSnapshotIdentifier)
	if err != nil {
		handleError(w, err)

		return
	}

	writeXMLResponse(w, XMLDeleteDBClusterSnapshotResponse{
		Xmlns:             rdsXMLNS,
		DBClusterSnapshot: convertToXMLDBClusterSnapshot(snapshot),
		RequestID:         uuid.New().String(),
	})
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

func clusterSnapshotFilterTarget(snapshot *DBClusterSnapshot) *rdsapi.FilterTarget {
	return &rdsapi.FilterTarget{
		ARN:          snapshot.DBClusterSnapshotArn,
		ClusterID:    snapshot.DBClusterIdentifier,
		Engine:       snapshot.Engine,
		SnapshotID:   snapshot.DBClusterSnapshotIdentifier,
		SnapshotType: snapshot.SnapshotType,
	}
}

func convertToXMLDBClusterSnapshot(snapshot *DBClusterSnapshot) XMLDBClusterSnapshot {
	return XMLDBClusterSnapshot{
		DBClusterSnapshotIdentifier: snapshot.DBClusterSnapshotIdentifier,
		DBClusterSnapshotArn:        snapshot.DBClusterSnapshotArn,
		DBClusterIdentifier:         snapshot.DBClusterIdentifier,
		Engine:                      snapshot.Engine,
		EngineVersion:               snapshot.EngineVersion,
		EngineMode:                  snapshot.EngineMode,
		Status:                      snapshot.Status,
		SnapshotType:                snapshot.SnapshotType,
		SnapshotCreateTime:          snapshot.SnapshotCreateTime.Format("2006-01-02T15:04:05.000Z"),
		ClusterCreateTime:           snapshot.ClusterCreateTime.Format("2006-01-02T15:04:05.000Z"),
		AllocatedStorage:            snapshot.AllocatedStorage,
		Port:                        snapshot.Port,
		AvailabilityZones:           XMLAvailabilityZones{Items: snapshot.AvailabilityZones},
		MasterUsername:              snapshot.MasterUsername,
		StorageEncrypted:            snapshot.StorageEncrypted,
		TagList:                     convertToXMLTagList(snapshot.Tags),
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

// XMLDescribeDBClusterSnapshotsResponse is the XML response for
// DescribeDBClusterSnapshots.
type XMLDescribeDBClusterSnapshotsResponse struct {
	XMLName            xml.Name              `xml:"DescribeDBClusterSnapshotsResponse"`
	Xmlns              string                `xml:"xmlns,attr"`
	DBClusterSnapshots XMLDBClusterSnapshots `xml:"DescribeDBClusterSnapshotsResult>DBClusterSnapshots"`
	Marker             string                `xml:"DescribeDBClusterSnapshotsResult>Marker,omitempty"`
	RequestID          string                `xml:"ResponseMetadata>RequestId"`
}

// XMLDBClusterSnapshots is a list of XML DB cluster snapshots.
type XMLDBClusterSnapshots struct {
	Items []XMLDBClusterSnapshot `xml:"DBClusterSnapshot"`
}

// XMLDeleteDBClusterSnapshotResponse is the XML response for
// DeleteDBClusterSnapshot.
type XMLDeleteDBClusterSnapshotResponse struct {
	XMLName           xml.Name             `xml:"DeleteDBClusterSnapshotResponse"`
	Xmlns             string               `xml:"xmlns,attr"`
	DBClusterSnapshot XMLDBClusterSnapshot `xml:"DeleteDBClusterSnapshotResult>DBClusterSnapshot"`
	RequestID         string               `xml:"ResponseMetadata>RequestId"`
}

// XMLDBClusterSnapshot is the XML representation of a DB cluster snapshot.
type XMLDBClusterSnapshot struct {
	DBClusterSnapshotIdentifier string               `xml:"DBClusterSnapshotIdentifier"`
	DBClusterSnapshotArn        string               `xml:"DBClusterSnapshotArn"`
	DBClusterIdentifier         string               `xml:"DBClusterIdentifier"`
	Engine                      string               `xml:"Engine"`
	EngineVersion               string               `xml:"EngineVersion,omitempty"`
	EngineMode                  string               `xml:"EngineMode,omitempty"`
	Status                      string               `xml:"Status"`
	SnapshotType                string               `xml:"SnapshotType"`
	SnapshotCreateTime          string               `xml:"SnapshotCreateTime"`
	ClusterCreateTime           string               `xml:"ClusterCreateTime"`
	AllocatedStorage            int32                `xml:"AllocatedStorage"`
	Port                        int32                `xml:"Port"`
	AvailabilityZones           XMLAvailabilityZones `xml:"AvailabilityZones"`
	MasterUsername              string               `xml:"MasterUsername,omitempty"`
	StorageEncrypted            bool                 `xml:"StorageEncrypted"`
	TagList                     XMLTagList           `xml:"TagList"`
}
