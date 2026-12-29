package rds

import (
	"context"
	"encoding/xml"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/sivchari/kumo/internal/service/rdsapi"
)

// arnParts is the number of colon-separated parts in an RDS resource ARN:
// arn:aws:rds:<region>:<account>:<type>:<id>.
const arnParts = 7

// ListTagsForResource handles the ListTagsForResource action.
func (s *Service) ListTagsForResource(w http.ResponseWriter, r *http.Request) {
	var req ListTagsForResourceInput
	if err := readQueryRequest(r, &req); err != nil {
		rdsapi.WriteError(w, errInvalidParameterValue, "Failed to parse request body", http.StatusBadRequest)

		return
	}

	if req.ResourceName == "" {
		rdsapi.WriteMissingParameter(w, "ResourceName")

		return
	}

	tags, err := s.storage.ListTagsForResource(r.Context(), req.ResourceName)
	if err != nil {
		handleError(w, err)

		return
	}

	rdsapi.WriteXML(w, XMLListTagsForResourceResponse{
		Xmlns:     rdsXMLNS,
		TagList:   convertToXMLTagList(tags),
		RequestID: uuid.New().String(),
	})
}

// AddTagsToResource handles the AddTagsToResource action.
func (s *Service) AddTagsToResource(w http.ResponseWriter, r *http.Request) {
	var req AddTagsToResourceInput
	if err := readQueryRequest(r, &req); err != nil {
		rdsapi.WriteError(w, errInvalidParameterValue, "Failed to parse request body", http.StatusBadRequest)

		return
	}

	switch {
	case req.ResourceName == "":
		rdsapi.WriteMissingParameter(w, "ResourceName")

		return
	case len(req.Tags) == 0:
		rdsapi.WriteMissingParameter(w, "Tags")

		return
	}

	for _, tag := range req.Tags {
		if tag.Key == "" {
			rdsapi.WriteError(w, errInvalidParameterValue, "Tag keys must not be empty.", http.StatusBadRequest)

			return
		}
	}

	if err := s.storage.AddTagsToResource(r.Context(), req.ResourceName, req.Tags); err != nil {
		handleError(w, err)

		return
	}

	rdsapi.WriteXML(w, XMLAddTagsToResourceResponse{
		Xmlns:     rdsXMLNS,
		RequestID: uuid.New().String(),
	})
}

// RemoveTagsFromResource handles the RemoveTagsFromResource action.
func (s *Service) RemoveTagsFromResource(w http.ResponseWriter, r *http.Request) {
	var req RemoveTagsFromResourceInput
	if err := readQueryRequest(r, &req); err != nil {
		rdsapi.WriteError(w, errInvalidParameterValue, "Failed to parse request body", http.StatusBadRequest)

		return
	}

	switch {
	case req.ResourceName == "":
		rdsapi.WriteMissingParameter(w, "ResourceName")

		return
	case len(req.TagKeys) == 0:
		rdsapi.WriteMissingParameter(w, "TagKeys")

		return
	}

	if err := s.storage.RemoveTagsFromResource(r.Context(), req.ResourceName, req.TagKeys); err != nil {
		handleError(w, err)

		return
	}

	rdsapi.WriteXML(w, XMLRemoveTagsFromResourceResponse{
		Xmlns:     rdsXMLNS,
		RequestID: uuid.New().String(),
	})
}

// ListTagsForResource returns the tags of the resource identified by arn.
func (m *MemoryStorage) ListTagsForResource(_ context.Context, arn string) ([]Tag, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	tags, err := m.resourceTagsLocked(arn)
	if err != nil {
		return nil, err
	}

	return slices.Clone(*tags), nil
}

// AddTagsToResource adds tags to the resource identified by arn, replacing the
// value of tags whose key is already present.
func (m *MemoryStorage) AddTagsToResource(_ context.Context, arn string, tags []Tag) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	current, err := m.resourceTagsLocked(arn)
	if err != nil {
		return err
	}

	for _, tag := range tags {
		if i := slices.IndexFunc(*current, func(t Tag) bool { return t.Key == tag.Key }); i >= 0 {
			(*current)[i].Value = tag.Value

			continue
		}

		*current = append(*current, tag)
	}

	m.saveLocked()

	return nil
}

// RemoveTagsFromResource removes the tags with the given keys from the resource
// identified by arn. Keys that are not present are ignored.
func (m *MemoryStorage) RemoveTagsFromResource(_ context.Context, arn string, keys []string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	current, err := m.resourceTagsLocked(arn)
	if err != nil {
		return err
	}

	*current = slices.DeleteFunc(*current, func(t Tag) bool { return slices.Contains(keys, t.Key) })

	m.saveLocked()

	return nil
}

// resourceTagsLocked returns the tag list of the resource identified by arn.
// The caller must hold m.mu.
func (m *MemoryStorage) resourceTagsLocked(arn string) (*[]Tag, error) {
	parts := strings.SplitN(arn, ":", arnParts)
	if len(parts) != arnParts || parts[0] != "arn" || parts[2] != serviceName {
		return nil, &Error{
			Code:    errInvalidParameterValue,
			Message: fmt.Sprintf("Invalid resource name: %s", arn),
		}
	}

	resourceType, id := parts[5], parts[6]

	switch resourceType {
	case arnTypeInstance:
		return m.instanceTagsLocked(arn, id)
	case arnTypeCluster:
		return m.clusterTagsLocked(arn, id)
	case arnTypeSnapshot:
		return m.snapshotTagsLocked(arn, id)
	case arnTypeClusterSnapshot:
		return m.clusterSnapshotTagsLocked(arn, id)
	case arnTypeSubnetGroup:
		return m.subnetGroupTagsLocked(arn, id)
	case arnTypeParamGroup:
		return m.parameterGroupTagsLocked(arn, id)
	case arnTypeClusterParamGroup:
		return m.clusterParameterGroupTagsLocked(arn, id)
	default:
		return nil, &Error{
			Code:    errInvalidParameterValue,
			Message: fmt.Sprintf("Unsupported resource type '%s' in resource name: %s", resourceType, arn),
		}
	}
}

func (m *MemoryStorage) instanceTagsLocked(arn, id string) (*[]Tag, error) {
	if instance, ok := m.Instances[rdsapi.StoredIdentifier(m.Instances, id)]; ok && strings.EqualFold(instance.DBInstanceArn, arn) {
		return &instance.Tags, nil
	}

	return nil, &Error{Code: errDBInstanceNotFound, Message: fmt.Sprintf("DB instance not found: %s", id)}
}

func (m *MemoryStorage) clusterTagsLocked(arn, id string) (*[]Tag, error) {
	if cluster, ok := m.Clusters[rdsapi.StoredIdentifier(m.Clusters, id)]; ok && strings.EqualFold(cluster.DBClusterArn, arn) {
		return &cluster.Tags, nil
	}

	return nil, &Error{Code: errDBClusterNotFound, Message: fmt.Sprintf("DB cluster not found: %s", id)}
}

func (m *MemoryStorage) snapshotTagsLocked(arn, id string) (*[]Tag, error) {
	if snapshot, ok := m.Snapshots[rdsapi.StoredIdentifier(m.Snapshots, id)]; ok && strings.EqualFold(snapshot.DBSnapshotArn, arn) {
		return &snapshot.Tags, nil
	}

	return nil, &Error{Code: errDBSnapshotNotFound, Message: fmt.Sprintf("DB snapshot not found: %s", id)}
}

func (m *MemoryStorage) clusterSnapshotTagsLocked(arn, id string) (*[]Tag, error) {
	if found, tags := m.ClusterSnapshots.Tags(id); tags != nil && strings.EqualFold(found, arn) {
		return tags, nil
	}

	return nil, &Error{Code: rdsapi.CodeClusterSnapshotNotFound, Message: fmt.Sprintf("DB cluster snapshot not found: %s", id)}
}

func (m *MemoryStorage) subnetGroupTagsLocked(arn, id string) (*[]Tag, error) {
	if group, ok := m.SubnetGroups[rdsapi.StoredIdentifier(m.SubnetGroups, id)]; ok && strings.EqualFold(group.DBSubnetGroupArn, arn) {
		return &group.Tags, nil
	}

	return nil, subnetGroupNotFoundError(id)
}

func (m *MemoryStorage) parameterGroupTagsLocked(arn, id string) (*[]Tag, error) {
	if group, ok := m.ParameterGroups[rdsapi.StoredIdentifier(m.ParameterGroups, id)]; ok && strings.EqualFold(group.DBParameterGroupArn, arn) {
		return &group.Tags, nil
	}

	return nil, parameterGroupNotFoundError(id)
}

func (m *MemoryStorage) clusterParameterGroupTagsLocked(arn, id string) (*[]Tag, error) {
	group, ok := m.ClusterParameterGroups[rdsapi.StoredIdentifier(m.ClusterParameterGroups, id)]
	if ok && strings.EqualFold(group.DBClusterParameterGroupArn, arn) {
		return &group.Tags, nil
	}

	return nil, clusterParameterGroupNotFoundError(id)
}

// XMLListTagsForResourceResponse is the XML response for ListTagsForResource.
type XMLListTagsForResourceResponse struct {
	XMLName   xml.Name   `xml:"ListTagsForResourceResponse"`
	Xmlns     string     `xml:"xmlns,attr"`
	TagList   XMLTagList `xml:"ListTagsForResourceResult>TagList"`
	RequestID string     `xml:"ResponseMetadata>RequestId"`
}

// XMLAddTagsToResourceResponse is the XML response for AddTagsToResource.
type XMLAddTagsToResourceResponse struct {
	XMLName   xml.Name `xml:"AddTagsToResourceResponse"`
	Xmlns     string   `xml:"xmlns,attr"`
	RequestID string   `xml:"ResponseMetadata>RequestId"`
}

// XMLRemoveTagsFromResourceResponse is the XML response for RemoveTagsFromResource.
type XMLRemoveTagsFromResourceResponse struct {
	XMLName   xml.Name `xml:"RemoveTagsFromResourceResponse"`
	Xmlns     string   `xml:"xmlns,attr"`
	RequestID string   `xml:"ResponseMetadata>RequestId"`
}

// XMLTagList is a list of XML tags.
type XMLTagList struct {
	Items []XMLTag `xml:"Tag"`
}

// XMLTag is the XML representation of a tag.
type XMLTag struct {
	Key   string `xml:"Key"`
	Value string `xml:"Value"`
}
