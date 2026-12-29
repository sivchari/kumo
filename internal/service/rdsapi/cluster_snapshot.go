package rdsapi

import (
	"cmp"
	"context"
	"encoding/xml"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"time"

	"github.com/google/uuid"
)

// The wire codes AWS sends for the calls on DB cluster snapshots.
const (
	CodeClusterSnapshotNotFound = "DBClusterSnapshotNotFoundFault"
	codeClusterSnapshotExists   = "DBClusterSnapshotAlreadyExistsFault"
)

// ParamClusterSnapshot names the DB cluster snapshot of a call.
const ParamClusterSnapshot = "DBClusterSnapshotIdentifier"

// The status and type of every snapshot kumo takes: it is ready at once, and a
// caller asked for it.
const (
	SnapshotStatusAvailable = "available"
	SnapshotTypeManual      = "manual"
)

// ClusterSnapshot is a snapshot of a DB cluster.
type ClusterSnapshot struct {
	DBClusterSnapshotIdentifier string
	DBClusterSnapshotArn        string
	DBClusterIdentifier         string
	Engine                      string
	EngineVersion               string
	EngineMode                  string
	Status                      string
	SnapshotType                string
	SnapshotCreateTime          time.Time
	ClusterCreateTime           time.Time
	AllocatedStorage            int32
	Port                        int32
	AvailabilityZones           []string
	MasterUsername              string
	StorageEncrypted            bool
	Tags                        []Tag
	// DbClusterResourceID is the resource ID of the cluster the snapshot is of.
	DbClusterResourceID string
}

// ClusterSnapshots are the DB cluster snapshots of a service by identifier,
// which its methods take in any case (see StoredIdentifier). The service guards
// them, and they are copied in and out.
type ClusterSnapshots map[string]*ClusterSnapshot

// Add stores snapshot as a manual snapshot taken now, giving it its ARN in
// region, unless its identifier is taken.
func (s ClusterSnapshots) Add(region string, snapshot *ClusterSnapshot) error {
	id := StoredIdentifier(s, snapshot.DBClusterSnapshotIdentifier)
	if _, exists := s[id]; exists {
		return codedError(codeClusterSnapshotExists, "DB cluster snapshot already exists: "+snapshot.DBClusterSnapshotIdentifier)
	}

	stored := snapshot.clone()
	stored.DBClusterSnapshotIdentifier = id
	stored.DBClusterSnapshotArn = ARN(region, ARNTypeClusterSnapshot, id)
	stored.Status = SnapshotStatusAvailable
	stored.SnapshotType = SnapshotTypeManual
	stored.SnapshotCreateTime = time.Now()
	s[id] = stored

	return nil
}

// Describe returns the snapshot identifier names, or every snapshot in the order
// of their identifiers if it is empty.
func (s ClusterSnapshots) Describe(identifier string) ([]ClusterSnapshot, error) {
	ids := slices.Sorted(maps.Keys(s))

	if identifier != "" {
		id := StoredIdentifier(s, identifier)
		if _, exists := s[id]; !exists {
			return nil, clusterSnapshotNotFound(identifier)
		}

		ids = []string{id}
	}

	snapshots := make([]ClusterSnapshot, 0, len(ids))
	for _, id := range ids {
		snapshots = append(snapshots, *s[id].clone())
	}

	return snapshots, nil
}

// Delete removes the snapshot identifier names and returns what it was.
func (s ClusterSnapshots) Delete(identifier string) (*ClusterSnapshot, error) {
	id := StoredIdentifier(s, identifier)

	snapshot, exists := s[id]
	if !exists {
		return nil, clusterSnapshotNotFound(identifier)
	}

	delete(s, id)

	return snapshot.clone(), nil
}

// Tags returns the ARN and the tag list of the snapshot identifier names, or a
// nil list if there is none.
func (s ClusterSnapshots) Tags(identifier string) (string, *[]Tag) {
	if snapshot, exists := s[StoredIdentifier(s, identifier)]; exists {
		return snapshot.DBClusterSnapshotArn, &snapshot.Tags
	}

	return "", nil
}

func (s *ClusterSnapshot) clone() *ClusterSnapshot {
	clone := *s
	clone.Tags = slices.Clone(s.Tags)
	clone.AvailabilityZones = slices.Clone(s.AvailabilityZones)

	return &clone
}

func clusterSnapshotNotFound(identifier string) error {
	return codedError(CodeClusterSnapshotNotFound, "DB cluster snapshot not found: "+identifier)
}

// ClusterSnapshotStore keeps the DB cluster snapshots of a service.
type ClusterSnapshotStore interface {
	DescribeDBClusterSnapshots(ctx context.Context, identifier string) ([]ClusterSnapshot, error)
	DeleteDBClusterSnapshot(ctx context.Context, identifier string) (*ClusterSnapshot, error)
}

// ClusterSnapshotCall answers a call on DB cluster snapshots from store with the
// response to write as XML.
type ClusterSnapshotCall func(r *http.Request, store ClusterSnapshotStore, xmlns string) (any, error)

// describeClusterSnapshotsRequest holds the parameters of
// DescribeDBClusterSnapshots.
type describeClusterSnapshotsRequest struct {
	DBClusterSnapshotIdentifier string
	DBClusterIdentifier         string
	DbClusterResourceID         string
	SnapshotType                string
	MaxRecords                  *int32
	Marker                      string
}

// DescribeClusterSnapshots answers DescribeDBClusterSnapshots. It also lists the
// snapshots of clusters that are gone, such as their final snapshots.
func DescribeClusterSnapshots(r *http.Request, store ClusterSnapshotStore, xmlns string) (any, error) {
	var req describeClusterSnapshotsRequest
	if err := ReadQueryRequest(r, &req); err != nil {
		return nil, codedError(codeInvalidParameterValue, "Failed to parse request body")
	}

	if req.DBClusterIdentifier != "" && req.DBClusterSnapshotIdentifier != "" {
		return nil, codedError(codeInvalidParameterCombination,
			"DBClusterIdentifier and DBClusterSnapshotIdentifier can not be specified together.")
	}

	filters, filterErr := ClusterSnapshotFilters(r.Form)
	maxRecords, maxErr := ResolveMaxRecords(req.MaxRecords)

	if err := cmp.Or(filterErr, maxErr); err != nil {
		return nil, fmt.Errorf("invalid parameters: %w", err)
	}

	snapshots, err := store.DescribeDBClusterSnapshots(r.Context(), req.DBClusterSnapshotIdentifier)
	if err != nil {
		return nil, fmt.Errorf("failed to describe DB cluster snapshots: %w", err)
	}

	snapshots = slices.DeleteFunc(snapshots, func(snapshot ClusterSnapshot) bool {
		return !matchesParam(req.DbClusterResourceID, snapshot.DbClusterResourceID) ||
			!MatchesIdentifier(req.DBClusterIdentifier, snapshot.DBClusterIdentifier) ||
			!matchesParam(req.SnapshotType, snapshot.SnapshotType) ||
			!filters.Match(&FilterTarget{
				ARN:          snapshot.DBClusterSnapshotArn,
				ClusterID:    snapshot.DBClusterIdentifier,
				Engine:       snapshot.Engine,
				SnapshotID:   snapshot.DBClusterSnapshotIdentifier,
				SnapshotType: snapshot.SnapshotType,
			})
	})

	nameOf := func(s ClusterSnapshot) string { return s.DBClusterSnapshotIdentifier }

	page, marker, err := PageByName(snapshots, nameOf, maxRecords, req.Marker)
	if err != nil {
		return nil, err
	}

	response := describeClusterSnapshotsResponse{Xmlns: xmlns, Marker: marker, RequestID: uuid.New().String()}
	response.Snapshots.Items = make([]xmlClusterSnapshot, 0, len(page))

	for i := range page {
		response.Snapshots.Items = append(response.Snapshots.Items, toXMLClusterSnapshot(&page[i]))
	}

	return response, nil
}

// CreateClusterSnapshotInput holds the parameters of CreateDBClusterSnapshot.
type CreateClusterSnapshotInput struct {
	DBClusterSnapshotIdentifier string
	DBClusterIdentifier         string
	Tags                        []Tag
}

// ClusterSnapshotTaker takes DB cluster snapshots.
type ClusterSnapshotTaker interface {
	CreateDBClusterSnapshot(ctx context.Context, input *CreateClusterSnapshotInput) (*ClusterSnapshot, error)
}

// CreateClusterSnapshot answers CreateDBClusterSnapshot.
func CreateClusterSnapshot(r *http.Request, store ClusterSnapshotTaker, xmlns string) (any, error) {
	var req CreateClusterSnapshotInput
	if err := ReadQueryRequest(r, &req); err != nil {
		return nil, codedError(codeInvalidParameterValue, "Failed to parse request body")
	}

	switch {
	case req.DBClusterSnapshotIdentifier == "":
		return nil, missingParameter(ParamClusterSnapshot)
	case req.DBClusterIdentifier == "":
		return nil, missingParameter("DBClusterIdentifier")
	}

	if err := CheckSnapshotIdentifier(ParamClusterSnapshot, req.DBClusterSnapshotIdentifier); err != nil {
		return nil, fmt.Errorf("invalid parameters: %w", err)
	}

	snapshot, err := store.CreateDBClusterSnapshot(r.Context(), &req)
	if err != nil {
		return nil, fmt.Errorf("failed to create a DB cluster snapshot: %w", err)
	}

	return createClusterSnapshotResponse{
		Xmlns:     xmlns,
		Snapshot:  toXMLClusterSnapshot(snapshot),
		RequestID: uuid.New().String(),
	}, nil
}

// DeleteClusterSnapshot answers DeleteDBClusterSnapshot.
func DeleteClusterSnapshot(r *http.Request, store ClusterSnapshotStore, xmlns string) (any, error) {
	var req struct{ DBClusterSnapshotIdentifier string }
	if err := ReadQueryRequest(r, &req); err != nil {
		return nil, codedError(codeInvalidParameterValue, "Failed to parse request body")
	}

	if req.DBClusterSnapshotIdentifier == "" {
		return nil, missingParameter(ParamClusterSnapshot)
	}

	snapshot, err := store.DeleteDBClusterSnapshot(r.Context(), req.DBClusterSnapshotIdentifier)
	if err != nil {
		return nil, fmt.Errorf("failed to delete a DB cluster snapshot: %w", err)
	}

	return deleteClusterSnapshotResponse{
		Xmlns:     xmlns,
		Snapshot:  toXMLClusterSnapshot(snapshot),
		RequestID: uuid.New().String(),
	}, nil
}

// matchesParam reports whether value passes the request parameter want, which
// selects every value if it is empty.
func matchesParam(want, value string) bool {
	return want == "" || want == value
}

type describeClusterSnapshotsResponse struct {
	XMLName   xml.Name `xml:"DescribeDBClusterSnapshotsResponse"`
	Xmlns     string   `xml:"xmlns,attr"`
	Snapshots struct {
		Items []xmlClusterSnapshot `xml:"DBClusterSnapshot"`
	} `xml:"DescribeDBClusterSnapshotsResult>DBClusterSnapshots"`
	Marker    string `xml:"DescribeDBClusterSnapshotsResult>Marker,omitempty"`
	RequestID string `xml:"ResponseMetadata>RequestId"`
}

type createClusterSnapshotResponse struct {
	XMLName   xml.Name           `xml:"CreateDBClusterSnapshotResponse"`
	Xmlns     string             `xml:"xmlns,attr"`
	Snapshot  xmlClusterSnapshot `xml:"CreateDBClusterSnapshotResult>DBClusterSnapshot"`
	RequestID string             `xml:"ResponseMetadata>RequestId"`
}

type deleteClusterSnapshotResponse struct {
	XMLName   xml.Name           `xml:"DeleteDBClusterSnapshotResponse"`
	Xmlns     string             `xml:"xmlns,attr"`
	Snapshot  xmlClusterSnapshot `xml:"DeleteDBClusterSnapshotResult>DBClusterSnapshot"`
	RequestID string             `xml:"ResponseMetadata>RequestId"`
}

type xmlClusterSnapshot struct {
	DBClusterSnapshotIdentifier string   `xml:"DBClusterSnapshotIdentifier"`
	DBClusterSnapshotArn        string   `xml:"DBClusterSnapshotArn"`
	DBClusterIdentifier         string   `xml:"DBClusterIdentifier"`
	Engine                      string   `xml:"Engine"`
	EngineVersion               string   `xml:"EngineVersion,omitempty"`
	EngineMode                  string   `xml:"EngineMode,omitempty"`
	Status                      string   `xml:"Status"`
	SnapshotType                string   `xml:"SnapshotType"`
	SnapshotCreateTime          string   `xml:"SnapshotCreateTime"`
	ClusterCreateTime           string   `xml:"ClusterCreateTime"`
	AllocatedStorage            int32    `xml:"AllocatedStorage"`
	Port                        int32    `xml:"Port"`
	AvailabilityZones           []string `xml:"AvailabilityZones>AvailabilityZone"`
	MasterUsername              string   `xml:"MasterUsername,omitempty"`
	StorageEncrypted            bool     `xml:"StorageEncrypted"`
	DbClusterResourceID         string   `xml:"DbClusterResourceId,omitempty"`
	TagList                     struct {
		Tags []Tag `xml:"Tag"`
	} `xml:"TagList"`
}

func toXMLClusterSnapshot(snapshot *ClusterSnapshot) xmlClusterSnapshot {
	converted := xmlClusterSnapshot{
		DBClusterSnapshotIdentifier: snapshot.DBClusterSnapshotIdentifier,
		DBClusterSnapshotArn:        snapshot.DBClusterSnapshotArn,
		DBClusterIdentifier:         snapshot.DBClusterIdentifier,
		Engine:                      snapshot.Engine,
		EngineVersion:               snapshot.EngineVersion,
		EngineMode:                  snapshot.EngineMode,
		Status:                      snapshot.Status,
		SnapshotType:                snapshot.SnapshotType,
		SnapshotCreateTime:          snapshot.SnapshotCreateTime.UTC().Format("2006-01-02T15:04:05.000Z"),
		ClusterCreateTime:           snapshot.ClusterCreateTime.UTC().Format("2006-01-02T15:04:05.000Z"),
		AllocatedStorage:            snapshot.AllocatedStorage,
		Port:                        snapshot.Port,
		AvailabilityZones:           snapshot.AvailabilityZones,
		MasterUsername:              snapshot.MasterUsername,
		StorageEncrypted:            snapshot.StorageEncrypted,
		DbClusterResourceID:         snapshot.DbClusterResourceID,
	}
	converted.TagList.Tags = snapshot.Tags

	return converted
}
