package rds

import (
	"context"
	"encoding/xml"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/sivchari/kumo/internal/service/rdsapi"
)

// paramClusterParameterGroupName names a DB cluster parameter group in requests.
const paramClusterParameterGroupName = "DBClusterParameterGroupName"

// defaultClusterParameterGroupDescription is what AWS calls the default group of
// a family.
const defaultClusterParameterGroupDescription = "Default cluster parameter group for "

func clusterParameterGroupNotFoundError(name string) error {
	return &Error{
		Code:    errDBParameterGroupNotFound,
		Message: fmt.Sprintf("DBClusterParameterGroup not found: %s", name),
	}
}

func clusterParameterGroupInUseError(name string) error {
	return &Error{
		Code: errInvalidDBParameterGroupState,
		Message: fmt.Sprintf(
			"One or more database clusters are still members of this parameter group %s, so the group cannot be deleted",
			name,
		),
	}
}

// changeableClusterParameterGroup returns the stored form of name, the group a
// request wants to action, and writes the error when name is missing or that of
// a default group.
func changeableClusterParameterGroup(w http.ResponseWriter, name, action string) (string, bool) {
	if name == "" {
		rdsapi.WriteMissingParameter(w, paramClusterParameterGroupName)

		return "", false
	}

	name = normalizeParameterGroupName(name)
	if isDefaultParameterGroup(name) {
		handleError(w, defaultParameterGroupError(action))

		return "", false
	}

	return name, true
}

// CreateDBClusterParameterGroup handles the CreateDBClusterParameterGroup action.
//
// DBParameterGroupFamily is accepted as is: kumo has no catalog of engine
// families to check it against.
func (s *Service) CreateDBClusterParameterGroup(w http.ResponseWriter, r *http.Request) {
	var req CreateDBClusterParameterGroupInput
	if err := readQueryRequest(r, &req); err != nil {
		rdsapi.WriteError(w, errInvalidParameterValue, "Failed to parse request body", http.StatusBadRequest)

		return
	}

	switch {
	case req.DBClusterParameterGroupName == "":
		rdsapi.WriteMissingParameter(w, paramClusterParameterGroupName)

		return
	case req.DBParameterGroupFamily == "":
		rdsapi.WriteMissingParameter(w, "DBParameterGroupFamily")

		return
	case req.Description == "":
		rdsapi.WriteMissingParameter(w, "Description")

		return
	}

	if err := validateParameterGroupName(paramClusterParameterGroupName, req.DBClusterParameterGroupName); err != nil {
		handleError(w, err)

		return
	}

	group, err := s.storage.CreateDBClusterParameterGroup(r.Context(), &DBClusterParameterGroup{
		DBClusterParameterGroupName: normalizeParameterGroupName(req.DBClusterParameterGroupName),
		DBParameterGroupFamily:      req.DBParameterGroupFamily,
		Description:                 req.Description,
		Tags:                        rdsapi.MergeTags(nil, req.Tags),
	})
	if err != nil {
		handleError(w, err)

		return
	}

	rdsapi.WriteXML(w, XMLCreateDBClusterParameterGroupResponse{
		Xmlns:                   rdsXMLNS,
		DBClusterParameterGroup: convertToXMLDBClusterParameterGroup(group),
		RequestID:               uuid.New().String(),
	})
}

// DescribeDBClusterParameterGroups handles the DescribeDBClusterParameterGroups
// action.
//
// Groups are returned ordered by name, at most MaxRecords per page. Default
// groups are returned only when asked for by name.
func (s *Service) DescribeDBClusterParameterGroups(w http.ResponseWriter, r *http.Request) {
	var req DescribeDBClusterParameterGroupsInput
	if err := readQueryRequest(r, &req); err != nil {
		rdsapi.WriteError(w, errInvalidParameterValue, "Failed to parse request body", http.StatusBadRequest)

		return
	}

	maxRecords, err := resolveMaxRecords(req.MaxRecords)
	if err != nil {
		handleError(w, err)

		return
	}

	name := normalizeParameterGroupName(req.DBClusterParameterGroupName)

	groups, err := s.storage.DescribeDBClusterParameterGroups(r.Context(), name)
	if err != nil {
		handleError(w, err)

		return
	}

	groups, nextMarker, err := pageByName(groups,
		func(g DBClusterParameterGroup) string { return g.DBClusterParameterGroupName }, maxRecords, req.Marker)
	if err != nil {
		handleError(w, err)

		return
	}

	items := make([]XMLDBClusterParameterGroup, 0, len(groups))
	for i := range groups {
		items = append(items, convertToXMLDBClusterParameterGroup(&groups[i]))
	}

	rdsapi.WriteXML(w, XMLDescribeDBClusterParameterGroupsResponse{
		Xmlns:                    rdsXMLNS,
		DBClusterParameterGroups: XMLDBClusterParameterGroups{Items: items},
		Marker:                   nextMarker,
		RequestID:                uuid.New().String(),
	})
}

// ModifyDBClusterParameterGroup handles the ModifyDBClusterParameterGroup action.
func (s *Service) ModifyDBClusterParameterGroup(w http.ResponseWriter, r *http.Request) {
	var req ModifyDBClusterParameterGroupInput
	if err := readQueryRequest(r, &req); err != nil {
		rdsapi.WriteError(w, errInvalidParameterValue, "Failed to parse request body", http.StatusBadRequest)

		return
	}

	name, ok := changeableClusterParameterGroup(w, req.DBClusterParameterGroupName, "modify")
	if !ok {
		return
	}

	if len(req.Parameters) == 0 {
		rdsapi.WriteMissingParameter(w, "Parameters")

		return
	}

	params, err := validateParameterInputs(req.Parameters, true)
	if err != nil {
		handleError(w, err)

		return
	}

	if err := s.storage.ModifyDBClusterParameterGroup(r.Context(), name, params); err != nil {
		handleError(w, err)

		return
	}

	rdsapi.WriteXML(w, XMLModifyDBClusterParameterGroupResponse{
		Xmlns:                       rdsXMLNS,
		DBClusterParameterGroupName: name,
		RequestID:                   uuid.New().String(),
	})
}

// ResetDBClusterParameterGroup handles the ResetDBClusterParameterGroup action,
// which selects what to reset as ResetDBParameterGroup does.
func (s *Service) ResetDBClusterParameterGroup(w http.ResponseWriter, r *http.Request) {
	var req ResetDBClusterParameterGroupInput
	if err := readQueryRequest(r, &req); err != nil {
		rdsapi.WriteError(w, errInvalidParameterValue, "Failed to parse request body", http.StatusBadRequest)

		return
	}

	name, ok := changeableClusterParameterGroup(w, req.DBClusterParameterGroupName, "reset")
	if !ok {
		return
	}

	params, err := validateParameterInputs(req.Parameters, false)
	if err != nil {
		handleError(w, err)

		return
	}

	names, resetAll := resetSelection(req.ResetAllParameters, params)

	if err := s.storage.ResetDBClusterParameterGroup(r.Context(), name, names, resetAll); err != nil {
		handleError(w, err)

		return
	}

	rdsapi.WriteXML(w, XMLResetDBClusterParameterGroupResponse{
		Xmlns:                       rdsXMLNS,
		DBClusterParameterGroupName: name,
		RequestID:                   uuid.New().String(),
	})
}

// DeleteDBClusterParameterGroup handles the DeleteDBClusterParameterGroup action.
func (s *Service) DeleteDBClusterParameterGroup(w http.ResponseWriter, r *http.Request) {
	var req DeleteDBClusterParameterGroupInput
	if err := readQueryRequest(r, &req); err != nil {
		rdsapi.WriteError(w, errInvalidParameterValue, "Failed to parse request body", http.StatusBadRequest)

		return
	}

	name, ok := changeableClusterParameterGroup(w, req.DBClusterParameterGroupName, "delete")
	if !ok {
		return
	}

	if err := s.storage.DeleteDBClusterParameterGroup(r.Context(), name); err != nil {
		handleError(w, err)

		return
	}

	rdsapi.WriteXML(w, XMLDeleteDBClusterParameterGroupResponse{
		Xmlns:     rdsXMLNS,
		RequestID: uuid.New().String(),
	})
}

// DescribeDBClusterParameters handles the DescribeDBClusterParameters action.
//
// As with DescribeDBParameters, only the parameters a caller has set are known.
func (s *Service) DescribeDBClusterParameters(w http.ResponseWriter, r *http.Request) {
	var req DescribeDBClusterParametersInput
	if err := readQueryRequest(r, &req); err != nil {
		rdsapi.WriteError(w, errInvalidParameterValue, "Failed to parse request body", http.StatusBadRequest)

		return
	}

	if req.DBClusterParameterGroupName == "" {
		rdsapi.WriteMissingParameter(w, paramClusterParameterGroupName)

		return
	}

	if err := validateParameterSource(req.Source); err != nil {
		handleError(w, err)

		return
	}

	maxRecords, err := resolveMaxRecords(req.MaxRecords)
	if err != nil {
		handleError(w, err)

		return
	}

	name := normalizeParameterGroupName(req.DBClusterParameterGroupName)

	params, err := s.storage.DescribeDBClusterParameters(r.Context(), name)
	if err != nil {
		handleError(w, err)

		return
	}

	if req.Source == parameterSourceSystem || req.Source == parameterSourceEngineDefault {
		params = nil
	}

	params, nextMarker, err := pageByName(params, func(p Parameter) string { return p.ParameterName }, maxRecords, req.Marker)
	if err != nil {
		handleError(w, err)

		return
	}

	rdsapi.WriteXML(w, XMLDescribeDBClusterParametersResponse{
		Xmlns:      rdsXMLNS,
		Parameters: convertToXMLParameters(params),
		Marker:     nextMarker,
		RequestID:  uuid.New().String(),
	})
}

// CreateDBClusterParameterGroup stores a new DB cluster parameter group.
func (m *MemoryStorage) CreateDBClusterParameterGroup(_ context.Context, group *DBClusterParameterGroup) (*DBClusterParameterGroup, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	name := group.DBClusterParameterGroupName
	if _, exists := m.ClusterParameterGroups[name]; exists {
		return nil, parameterGroupExistsError(name)
	}

	stored := cloneClusterParameterGroup(group)
	stored.DBClusterParameterGroupArn = m.arn(arnTypeClusterParamGroup, name)
	stored.Parameters = nil
	m.ClusterParameterGroups[name] = stored

	m.saveLocked()

	return cloneClusterParameterGroup(stored), nil
}

// DescribeDBClusterParameterGroups returns the named group, which may be a
// default one, or all the groups callers created, ordered by name, when name is
// empty.
func (m *MemoryStorage) DescribeDBClusterParameterGroups(_ context.Context, name string) ([]DBClusterParameterGroup, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	if name != "" {
		group, err := m.clusterParameterGroupByNameLocked(name)
		if err != nil {
			return nil, err
		}

		return []DBClusterParameterGroup{*cloneClusterParameterGroup(group)}, nil
	}

	groups := make([]DBClusterParameterGroup, 0, len(m.ClusterParameterGroups))
	for _, groupName := range slices.Sorted(maps.Keys(m.ClusterParameterGroups)) {
		groups = append(groups, *cloneClusterParameterGroup(m.ClusterParameterGroups[groupName]))
	}

	return groups, nil
}

// ModifyDBClusterParameterGroup sets params on the group, replacing the value
// and apply method of a parameter that is already set.
func (m *MemoryStorage) ModifyDBClusterParameterGroup(_ context.Context, name string, params []Parameter) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	group, exists := m.ClusterParameterGroups[name]
	if !exists {
		return clusterParameterGroupNotFoundError(name)
	}

	group.Parameters = setParameters(group.Parameters, params)

	m.saveLocked()

	return nil
}

// ResetDBClusterParameterGroup removes every parameter from the group when
// resetAll is true, and otherwise the parameters called names.
func (m *MemoryStorage) ResetDBClusterParameterGroup(_ context.Context, name string, names []string, resetAll bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	group, exists := m.ClusterParameterGroups[name]
	if !exists {
		return clusterParameterGroupNotFoundError(name)
	}

	group.Parameters = resetParameters(group.Parameters, names, resetAll)

	m.saveLocked()

	return nil
}

// DeleteDBClusterParameterGroup deletes a group that no DB cluster of RDS,
// Neptune or DocumentDB uses.
func (m *MemoryStorage) DeleteDBClusterParameterGroup(_ context.Context, name string) error {
	// The namespace locks come before m.mu.
	release := m.namespace.LockGroups()
	defer release()

	elsewhere := m.namespace.GroupUser(m, rdsapi.ClusterParameterGroup, name)

	m.mu.Lock()
	defer m.mu.Unlock()

	if _, exists := m.ClusterParameterGroups[name]; !exists {
		return clusterParameterGroupNotFoundError(name)
	}

	if elsewhere != "" {
		return clusterParameterGroupInUseError(name)
	}

	for _, cluster := range m.Clusters {
		if cluster.DBClusterParameterGroupName == name {
			return clusterParameterGroupInUseError(name)
		}
	}

	delete(m.ClusterParameterGroups, name)

	m.saveLocked()

	return nil
}

// DescribeDBClusterParameters returns the parameters set on the group ordered by
// name. A default group has none.
func (m *MemoryStorage) DescribeDBClusterParameters(_ context.Context, name string) ([]Parameter, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	group, err := m.clusterParameterGroupByNameLocked(name)
	if err != nil {
		return nil, err
	}

	params := slices.Clone(group.Parameters)
	slices.SortFunc(params, func(a, b Parameter) int { return strings.Compare(a.ParameterName, b.ParameterName) })

	return params, nil
}

// HoldsGroup reports whether RDS holds the group of kind called name, which the
// instances and clusters of Neptune and DocumentDB can use. Default parameter
// groups are not held: every service has them.
func (m *MemoryStorage) HoldsGroup(kind rdsapi.GroupKind, name string) bool {
	m.mu.RLock()
	defer m.mu.RUnlock()

	if kind == rdsapi.ParameterGroup {
		return rdsapi.HoldsIdentifier(m.ParameterGroups, name)
	}

	return kind == rdsapi.ClusterParameterGroup && rdsapi.HoldsIdentifier(m.ClusterParameterGroups, name)
}

// clusterParameterGroupByNameLocked returns the group called name, making up
// the default group of a family, which is not stored. The caller must hold m.mu.
func (m *MemoryStorage) clusterParameterGroupByNameLocked(name string) (*DBClusterParameterGroup, error) {
	if family, ok := rdsapi.DefaultClusterParameterGroupFamily(name); ok {
		return &DBClusterParameterGroup{
			DBClusterParameterGroupName: name,
			DBParameterGroupFamily:      family,
			Description:                 defaultClusterParameterGroupDescription + family,
			DBClusterParameterGroupArn:  m.arn(arnTypeClusterParamGroup, name),
		}, nil
	}

	if group, exists := m.ClusterParameterGroups[name]; exists {
		return group, nil
	}

	return nil, clusterParameterGroupNotFoundError(name)
}

// clusterParameterGroupLocked returns the name under which a DB cluster stores
// the group a request names, which is "" when it names none, and an error when
// there is no such group. The caller must hold m.mu.
func (m *MemoryStorage) clusterParameterGroupLocked(name string) (string, error) {
	if name == "" {
		return "", nil
	}

	name = normalizeParameterGroupName(name)
	if _, err := m.clusterParameterGroupByNameLocked(name); err != nil {
		return "", fmt.Errorf("failed to use the cluster parameter group: %w", rdsapi.ClusterParameterGroupNotFound(name))
	}

	return name, nil
}

// clusterGroupsLocked checks that the groups a new DB cluster names exist, and
// returns the name under which it stores its parameter group. The caller must
// hold m.mu.
func (m *MemoryStorage) clusterGroupsLocked(input *CreateDBClusterInput) (string, error) {
	if input.DBSubnetGroupName != "" {
		if _, exists := m.SubnetGroups[input.DBSubnetGroupName]; !exists {
			return "", subnetGroupNotFoundError(input.DBSubnetGroupName)
		}
	}

	return m.clusterParameterGroupLocked(input.DBClusterParameterGroupName)
}

func cloneClusterParameterGroup(group *DBClusterParameterGroup) *DBClusterParameterGroup {
	clone := *group
	clone.Parameters = slices.Clone(group.Parameters)
	clone.Tags = slices.Clone(group.Tags)

	return &clone
}

func convertToXMLDBClusterParameterGroup(group *DBClusterParameterGroup) XMLDBClusterParameterGroup {
	return XMLDBClusterParameterGroup{
		DBClusterParameterGroupName: group.DBClusterParameterGroupName,
		DBParameterGroupFamily:      group.DBParameterGroupFamily,
		Description:                 group.Description,
		DBClusterParameterGroupArn:  group.DBClusterParameterGroupArn,
	}
}

// XML response types.

// XMLCreateDBClusterParameterGroupResponse is the XML response for CreateDBClusterParameterGroup.
type XMLCreateDBClusterParameterGroupResponse struct {
	XMLName                 xml.Name                   `xml:"CreateDBClusterParameterGroupResponse"`
	Xmlns                   string                     `xml:"xmlns,attr"`
	DBClusterParameterGroup XMLDBClusterParameterGroup `xml:"CreateDBClusterParameterGroupResult>DBClusterParameterGroup"`
	RequestID               string                     `xml:"ResponseMetadata>RequestId"`
}

// XMLDescribeDBClusterParameterGroupsResponse is the XML response for DescribeDBClusterParameterGroups.
type XMLDescribeDBClusterParameterGroupsResponse struct {
	XMLName                  xml.Name                    `xml:"DescribeDBClusterParameterGroupsResponse"`
	Xmlns                    string                      `xml:"xmlns,attr"`
	DBClusterParameterGroups XMLDBClusterParameterGroups `xml:"DescribeDBClusterParameterGroupsResult>DBClusterParameterGroups"`
	Marker                   string                      `xml:"DescribeDBClusterParameterGroupsResult>Marker,omitempty"`
	RequestID                string                      `xml:"ResponseMetadata>RequestId"`
}

// XMLModifyDBClusterParameterGroupResponse is the XML response for ModifyDBClusterParameterGroup.
type XMLModifyDBClusterParameterGroupResponse struct {
	XMLName                     xml.Name `xml:"ModifyDBClusterParameterGroupResponse"`
	Xmlns                       string   `xml:"xmlns,attr"`
	DBClusterParameterGroupName string   `xml:"ModifyDBClusterParameterGroupResult>DBClusterParameterGroupName"`
	RequestID                   string   `xml:"ResponseMetadata>RequestId"`
}

// XMLResetDBClusterParameterGroupResponse is the XML response for ResetDBClusterParameterGroup.
type XMLResetDBClusterParameterGroupResponse struct {
	XMLName                     xml.Name `xml:"ResetDBClusterParameterGroupResponse"`
	Xmlns                       string   `xml:"xmlns,attr"`
	DBClusterParameterGroupName string   `xml:"ResetDBClusterParameterGroupResult>DBClusterParameterGroupName"`
	RequestID                   string   `xml:"ResponseMetadata>RequestId"`
}

// XMLDeleteDBClusterParameterGroupResponse is the XML response for DeleteDBClusterParameterGroup.
type XMLDeleteDBClusterParameterGroupResponse struct {
	XMLName   xml.Name `xml:"DeleteDBClusterParameterGroupResponse"`
	Xmlns     string   `xml:"xmlns,attr"`
	RequestID string   `xml:"ResponseMetadata>RequestId"`
}

// XMLDescribeDBClusterParametersResponse is the XML response for DescribeDBClusterParameters.
type XMLDescribeDBClusterParametersResponse struct {
	XMLName    xml.Name      `xml:"DescribeDBClusterParametersResponse"`
	Xmlns      string        `xml:"xmlns,attr"`
	Parameters XMLParameters `xml:"DescribeDBClusterParametersResult>Parameters"`
	Marker     string        `xml:"DescribeDBClusterParametersResult>Marker,omitempty"`
	RequestID  string        `xml:"ResponseMetadata>RequestId"`
}

// XMLDBClusterParameterGroup is the XML representation of a DB cluster parameter group.
type XMLDBClusterParameterGroup struct {
	DBClusterParameterGroupName string `xml:"DBClusterParameterGroupName"`
	DBParameterGroupFamily      string `xml:"DBParameterGroupFamily"`
	Description                 string `xml:"Description"`
	DBClusterParameterGroupArn  string `xml:"DBClusterParameterGroupArn,omitempty"`
}

// XMLDBClusterParameterGroups is a list of XML DB cluster parameter groups.
type XMLDBClusterParameterGroups struct {
	Items []XMLDBClusterParameterGroup `xml:"DBClusterParameterGroup"`
}
