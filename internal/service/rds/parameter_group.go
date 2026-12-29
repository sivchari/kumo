package rds

import (
	"context"
	"encoding/xml"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/sivchari/kumo/internal/service/rdsapi"
)

// defaultParameterGroupDescription is what AWS calls the default group of a
// family.
const defaultParameterGroupDescription = "Default parameter group for "

// parameterGroupNamePattern is the character set AWS allows in a DB parameter
// group name: it starts with a letter and continues with letters, numbers or
// hyphens.
var parameterGroupNamePattern = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9-]*$`)

// normalizeParameterGroupName returns the form in which AWS stores and matches
// DB parameter group names, which is lowercase.
func normalizeParameterGroupName(name string) string {
	return strings.ToLower(name)
}

// validateParameterGroupName checks name, the value of the request parameter
// field, against the constraints on the names of parameter groups: 1 to 255
// letters, numbers or hyphens, starting with a letter, with no trailing hyphen
// and no two consecutive hyphens. Names with a period, such as the
// "default.<family>" groups AWS owns, fail the character check.
func validateParameterGroupName(field, name string) error {
	if len(name) > maxParameterGroupNameLength ||
		!parameterGroupNamePattern.MatchString(name) ||
		strings.HasSuffix(name, "-") ||
		strings.Contains(name, "--") {
		return &Error{
			Code: errInvalidParameterValue,
			Message: "The parameter " + field + " is not a valid identifier. " +
				"Identifiers must begin with a letter; must contain only ASCII letters, digits, and hyphens; " +
				"and must not end with a hyphen or contain two consecutive hyphens.",
		}
	}

	return nil
}

func isDefaultParameterGroup(name string) bool {
	return strings.HasPrefix(name, defaultParameterGroupPrefix)
}

func parameterGroupExistsError(name string) error {
	return &Error{
		Code:    errDBParameterGroupAlreadyExists,
		Message: fmt.Sprintf("Parameter group %s already exists", name),
	}
}

func parameterGroupNotFoundError(name string) error {
	return &Error{
		Code:    errDBParameterGroupNotFound,
		Message: fmt.Sprintf("DBParameterGroup not found: %s", name),
	}
}

// defaultParameterGroupError reports an attempt to change a default parameter
// group, which AWS owns and keeps read-only.
func defaultParameterGroupError(action string) error {
	return &Error{
		Code:    errInvalidDBParameterGroupState,
		Message: fmt.Sprintf("Cannot %s a default parameter group.", action),
	}
}

func parameterGroupInUseError(name string) error {
	return &Error{
		Code: errInvalidDBParameterGroupState,
		Message: fmt.Sprintf(
			"One or more database instances are still members of this parameter group %s, so the group cannot be deleted",
			name,
		),
	}
}

// validateParameterInputs checks the parameters of a Modify or Reset request
// and returns them as stored. A Reset request does not carry values, so
// requireValue is false for it.
func validateParameterInputs(inputs []ParameterInput, requireValue bool) ([]Parameter, error) {
	if len(inputs) > maxParametersPerRequest {
		return nil, &Error{
			Code:    errInvalidParameterValue,
			Message: fmt.Sprintf("Cannot modify more than %d parameters in a single request", maxParametersPerRequest),
		}
	}

	params := make([]Parameter, 0, len(inputs))

	for _, in := range inputs {
		switch {
		case in.ParameterName == "":
			return nil, missingParameterError("ParameterName")
		case requireValue && in.ParameterValue == nil:
			return nil, missingParameterError("ParameterValue")
		case requireValue && in.ApplyMethod == "":
			return nil, missingParameterError("ApplyMethod")
		case in.ApplyMethod != "" && in.ApplyMethod != applyMethodImmediate && in.ApplyMethod != applyMethodPendingReboot:
			return nil, &Error{
				Code: errInvalidParameterValue,
				Message: fmt.Sprintf("Invalid value %q for ApplyMethod. Valid values are %s, %s.",
					in.ApplyMethod, applyMethodImmediate, applyMethodPendingReboot),
			}
		}

		param := Parameter{ParameterName: in.ParameterName, ApplyMethod: in.ApplyMethod}
		if in.ParameterValue != nil {
			param.ParameterValue = *in.ParameterValue
		}

		params = append(params, param)
	}

	return params, nil
}

// CreateDBParameterGroup handles the CreateDBParameterGroup action.
//
// DBParameterGroupFamily is accepted as is: kumo has no catalog of engine
// families to check it against.
func (s *Service) CreateDBParameterGroup(w http.ResponseWriter, r *http.Request) {
	var req CreateDBParameterGroupInput
	if err := readQueryRequest(r, &req); err != nil {
		rdsapi.WriteError(w, errInvalidParameterValue, "Failed to parse request body", http.StatusBadRequest)

		return
	}

	switch {
	case req.DBParameterGroupName == "":
		rdsapi.WriteMissingParameter(w, "DBParameterGroupName")

		return
	case req.DBParameterGroupFamily == "":
		rdsapi.WriteMissingParameter(w, "DBParameterGroupFamily")

		return
	case req.Description == "":
		rdsapi.WriteMissingParameter(w, "Description")

		return
	}

	if err := validateParameterGroupName("DBParameterGroupName", req.DBParameterGroupName); err != nil {
		handleError(w, err)

		return
	}

	group, err := s.storage.CreateDBParameterGroup(r.Context(), &DBParameterGroup{
		DBParameterGroupName:   normalizeParameterGroupName(req.DBParameterGroupName),
		DBParameterGroupFamily: req.DBParameterGroupFamily,
		Description:            req.Description,
		Tags:                   rdsapi.MergeTags(nil, req.Tags),
	})
	if err != nil {
		handleError(w, err)

		return
	}

	rdsapi.WriteXML(w, XMLCreateDBParameterGroupResponse{
		Xmlns:            rdsXMLNS,
		DBParameterGroup: convertToXMLDBParameterGroup(group),
		RequestID:        uuid.New().String(),
	})
}

// DescribeDBParameterGroups handles the DescribeDBParameterGroups action.
//
// Groups are returned ordered by name, at most MaxRecords per page; Marker
// continues after the last group of the previous page.
func (s *Service) DescribeDBParameterGroups(w http.ResponseWriter, r *http.Request) {
	var req DescribeDBParameterGroupsInput
	if err := readQueryRequest(r, &req); err != nil {
		rdsapi.WriteError(w, errInvalidParameterValue, "Failed to parse request body", http.StatusBadRequest)

		return
	}

	maxRecords, err := resolveMaxRecords(req.MaxRecords)
	if err != nil {
		handleError(w, err)

		return
	}

	groups, err := s.storage.DescribeDBParameterGroups(r.Context(), normalizeParameterGroupName(req.DBParameterGroupName))
	if err != nil {
		handleError(w, err)

		return
	}

	groups, nextMarker, err := pageByName(groups, func(g DBParameterGroup) string { return g.DBParameterGroupName }, maxRecords, req.Marker)
	if err != nil {
		handleError(w, err)

		return
	}

	items := make([]XMLDBParameterGroup, 0, len(groups))
	for i := range groups {
		items = append(items, convertToXMLDBParameterGroup(&groups[i]))
	}

	rdsapi.WriteXML(w, XMLDescribeDBParameterGroupsResponse{
		Xmlns:             rdsXMLNS,
		DBParameterGroups: XMLDBParameterGroups{Items: items},
		Marker:            nextMarker,
		RequestID:         uuid.New().String(),
	})
}

// ModifyDBParameterGroup handles the ModifyDBParameterGroup action.
//
// ApplyMethod is stored exactly as sent, because clients such as Terraform read
// it back and compare it.
func (s *Service) ModifyDBParameterGroup(w http.ResponseWriter, r *http.Request) {
	var req ModifyDBParameterGroupInput
	if err := readQueryRequest(r, &req); err != nil {
		rdsapi.WriteError(w, errInvalidParameterValue, "Failed to parse request body", http.StatusBadRequest)

		return
	}

	switch {
	case req.DBParameterGroupName == "":
		rdsapi.WriteMissingParameter(w, "DBParameterGroupName")

		return
	case len(req.Parameters) == 0:
		rdsapi.WriteMissingParameter(w, "Parameters")

		return
	}

	name := normalizeParameterGroupName(req.DBParameterGroupName)
	if isDefaultParameterGroup(name) {
		handleError(w, defaultParameterGroupError("modify"))

		return
	}

	params, err := validateParameterInputs(req.Parameters, true)
	if err != nil {
		handleError(w, err)

		return
	}

	if err := s.storage.ModifyDBParameterGroup(r.Context(), name, params); err != nil {
		handleError(w, err)

		return
	}

	rdsapi.WriteXML(w, XMLModifyDBParameterGroupResponse{
		Xmlns:                rdsXMLNS,
		DBParameterGroupName: name,
		RequestID:            uuid.New().String(),
	})
}

// ResetDBParameterGroup handles the ResetDBParameterGroup action.
//
// The listed parameters are removed from the group, or all of them when
// ResetAllParameters is true or when the request names no parameters, which is
// the AWS default. A listed parameter the group does not hold is ignored.
func (s *Service) ResetDBParameterGroup(w http.ResponseWriter, r *http.Request) {
	var req ResetDBParameterGroupInput
	if err := readQueryRequest(r, &req); err != nil {
		rdsapi.WriteError(w, errInvalidParameterValue, "Failed to parse request body", http.StatusBadRequest)

		return
	}

	if req.DBParameterGroupName == "" {
		rdsapi.WriteMissingParameter(w, "DBParameterGroupName")

		return
	}

	name := normalizeParameterGroupName(req.DBParameterGroupName)
	if isDefaultParameterGroup(name) {
		handleError(w, defaultParameterGroupError("reset"))

		return
	}

	params, err := validateParameterInputs(req.Parameters, false)
	if err != nil {
		handleError(w, err)

		return
	}

	names, resetAll := resetSelection(req.ResetAllParameters, params)

	if err := s.storage.ResetDBParameterGroup(r.Context(), name, names, resetAll); err != nil {
		handleError(w, err)

		return
	}

	rdsapi.WriteXML(w, XMLResetDBParameterGroupResponse{
		Xmlns:                rdsXMLNS,
		DBParameterGroupName: name,
		RequestID:            uuid.New().String(),
	})
}

// DeleteDBParameterGroup handles the DeleteDBParameterGroup action.
func (s *Service) DeleteDBParameterGroup(w http.ResponseWriter, r *http.Request) {
	var req DeleteDBParameterGroupInput
	if err := readQueryRequest(r, &req); err != nil {
		rdsapi.WriteError(w, errInvalidParameterValue, "Failed to parse request body", http.StatusBadRequest)

		return
	}

	if req.DBParameterGroupName == "" {
		rdsapi.WriteMissingParameter(w, "DBParameterGroupName")

		return
	}

	name := normalizeParameterGroupName(req.DBParameterGroupName)
	if isDefaultParameterGroup(name) {
		handleError(w, defaultParameterGroupError("delete"))

		return
	}

	if err := s.storage.DeleteDBParameterGroup(r.Context(), name); err != nil {
		handleError(w, err)

		return
	}

	rdsapi.WriteXML(w, XMLDeleteDBParameterGroupResponse{
		Xmlns:     rdsXMLNS,
		RequestID: uuid.New().String(),
	})
}

// DescribeDBParameters handles the DescribeDBParameters action.
//
// Only parameters a caller has set are known, and they all have the source
// "user"; the sources "system" and "engine-default" therefore select nothing.
// Parameters are ordered by name, at most MaxRecords per page.
func (s *Service) DescribeDBParameters(w http.ResponseWriter, r *http.Request) {
	var req DescribeDBParametersInput
	if err := readQueryRequest(r, &req); err != nil {
		rdsapi.WriteError(w, errInvalidParameterValue, "Failed to parse request body", http.StatusBadRequest)

		return
	}

	if req.DBParameterGroupName == "" {
		rdsapi.WriteMissingParameter(w, "DBParameterGroupName")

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

	params, err := s.storage.DescribeDBParameters(r.Context(), normalizeParameterGroupName(req.DBParameterGroupName))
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

	rdsapi.WriteXML(w, XMLDescribeDBParametersResponse{
		Xmlns:      rdsXMLNS,
		Parameters: convertToXMLParameters(params),
		Marker:     nextMarker,
		RequestID:  uuid.New().String(),
	})
}

// validateParameterSource rejects a DescribeDBParameters Source other than the
// ones AWS defines.
func validateParameterSource(source string) error {
	switch source {
	case "", parameterSourceUser, parameterSourceSystem, parameterSourceEngineDefault:
		return nil
	default:
		return &Error{
			Code: errInvalidParameterValue,
			Message: fmt.Sprintf("Invalid value %q for Source. Valid values are %s, %s, %s.",
				source, parameterSourceUser, parameterSourceSystem, parameterSourceEngineDefault),
		}
	}
}

// CreateDBParameterGroup stores a new DB parameter group.
func (m *MemoryStorage) CreateDBParameterGroup(_ context.Context, group *DBParameterGroup) (*DBParameterGroup, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if _, exists := m.ParameterGroups[group.DBParameterGroupName]; exists {
		return nil, parameterGroupExistsError(group.DBParameterGroupName)
	}

	stored := cloneParameterGroup(group)
	stored.DBParameterGroupArn = m.dbParameterGroupArn(group.DBParameterGroupName)
	stored.Parameters = nil
	m.ParameterGroups[stored.DBParameterGroupName] = stored

	m.saveLocked()

	return cloneParameterGroup(stored), nil
}

// DescribeDBParameterGroups returns the named group, which may be a default
// one, or all the groups callers created, ordered by name, when name is empty.
func (m *MemoryStorage) DescribeDBParameterGroups(_ context.Context, name string) ([]DBParameterGroup, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	if name != "" {
		group, err := m.parameterGroupByNameLocked(name)
		if err != nil {
			return nil, err
		}

		return []DBParameterGroup{*cloneParameterGroup(group)}, nil
	}

	names := make([]string, 0, len(m.ParameterGroups))
	for groupName := range m.ParameterGroups {
		names = append(names, groupName)
	}

	slices.Sort(names)

	groups := make([]DBParameterGroup, 0, len(names))
	for _, groupName := range names {
		groups = append(groups, *cloneParameterGroup(m.ParameterGroups[groupName]))
	}

	return groups, nil
}

// ModifyDBParameterGroup sets params on the group, replacing the value and
// apply method of a parameter that is already set.
func (m *MemoryStorage) ModifyDBParameterGroup(_ context.Context, name string, params []Parameter) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	group, exists := m.ParameterGroups[name]
	if !exists {
		return parameterGroupNotFoundError(name)
	}

	group.Parameters = setParameters(group.Parameters, params)

	m.saveLocked()

	return nil
}

// ResetDBParameterGroup removes every parameter from the group when resetAll is
// true, and otherwise the parameters called names.
func (m *MemoryStorage) ResetDBParameterGroup(_ context.Context, name string, names []string, resetAll bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	group, exists := m.ParameterGroups[name]
	if !exists {
		return parameterGroupNotFoundError(name)
	}

	group.Parameters = resetParameters(group.Parameters, names, resetAll)

	m.saveLocked()

	return nil
}

// setParameters returns current with params, which replace the value and apply
// method of the parameters already set.
func setParameters(current, params []Parameter) []Parameter {
	for _, param := range params {
		if i := slices.IndexFunc(current, func(p Parameter) bool { return p.ParameterName == param.ParameterName }); i >= 0 {
			current[i] = param

			continue
		}

		current = append(current, param)
	}

	return current
}

// resetParameters returns current without the parameters called names, or
// without any when resetAll is true.
func resetParameters(current []Parameter, names []string, resetAll bool) []Parameter {
	if resetAll {
		return nil
	}

	return slices.DeleteFunc(current, func(p Parameter) bool { return slices.Contains(names, p.ParameterName) })
}

// resetSelection returns what a Reset request listing params resets: all the
// parameters when all says so, or when it is not given and none are listed, and
// otherwise the listed ones.
func resetSelection(all *bool, params []Parameter) (names []string, resetAll bool) {
	names = make([]string, 0, len(params))
	for _, param := range params {
		names = append(names, param.ParameterName)
	}

	return names, (all != nil && *all) || (all == nil && len(params) == 0)
}

// DeleteDBParameterGroup deletes a parameter group that no DB instance of RDS,
// Neptune or DocumentDB uses.
func (m *MemoryStorage) DeleteDBParameterGroup(_ context.Context, name string) error {
	// The namespace locks come before m.mu.
	release := m.namespace.LockGroups()
	defer release()

	elsewhere := m.namespace.GroupUser(m, rdsapi.ParameterGroup, name)

	m.mu.Lock()
	defer m.mu.Unlock()

	if _, exists := m.ParameterGroups[name]; !exists {
		return parameterGroupNotFoundError(name)
	}

	if elsewhere != "" {
		return parameterGroupInUseError(name)
	}

	for _, instance := range m.Instances {
		if slices.ContainsFunc(instance.DBParameterGroups, func(s DBParameterGroupStatus) bool { return s.DBParameterGroupName == name }) {
			return parameterGroupInUseError(name)
		}
	}

	delete(m.ParameterGroups, name)

	m.saveLocked()

	return nil
}

// DescribeDBParameters returns the parameters set on the group ordered by name.
func (m *MemoryStorage) DescribeDBParameters(_ context.Context, name string) ([]Parameter, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	group, err := m.parameterGroupByNameLocked(name)
	if err != nil {
		return nil, err
	}

	params := slices.Clone(group.Parameters)
	slices.SortFunc(params, func(a, b Parameter) int { return strings.Compare(a.ParameterName, b.ParameterName) })

	return params, nil
}

// parameterGroupByNameLocked returns the group called name, making up the
// default group of a family, which is not stored. The caller must hold m.mu.
func (m *MemoryStorage) parameterGroupByNameLocked(name string) (*DBParameterGroup, error) {
	if family, ok := rdsapi.DefaultParameterGroupFamily(name); ok {
		return &DBParameterGroup{
			DBParameterGroupName:   name,
			DBParameterGroupFamily: family,
			Description:            defaultParameterGroupDescription + family,
			DBParameterGroupArn:    m.dbParameterGroupArn(name),
		}, nil
	}

	if group, exists := m.ParameterGroups[name]; exists {
		return group, nil
	}

	return nil, parameterGroupNotFoundError(name)
}

// checkInstanceParameterGroupLocked checks that the group a DB instance names,
// if any, exists. The caller must hold m.mu.
func (m *MemoryStorage) checkInstanceParameterGroupLocked(name string) error {
	if name == "" {
		return nil
	}

	_, err := m.parameterGroupByNameLocked(name)

	return err
}

// upgradeClusterLocked sets the engine version of cluster, which its instances
// share, and drops their default parameter groups: each belongs to the family of
// one version. The caller must hold m.mu.
func (m *MemoryStorage) upgradeClusterLocked(cluster *DBCluster, engineVersion string) {
	cluster.EngineVersion = engineVersion

	if isDefaultParameterGroup(cluster.DBClusterParameterGroupName) {
		cluster.DBClusterParameterGroupName = ""
	}

	for _, member := range cluster.DBClusterMembers {
		if instance, exists := m.Instances[member.DBInstanceIdentifier]; exists {
			forgetDefaultParameterGroups(instance)
		}
	}
}

// upgradeInstance sets the engine version of instance to engineVersion, which
// is empty when a request gives none.
func upgradeInstance(instance *DBInstance, engineVersion string) {
	if engineVersion != "" && engineVersion != instance.EngineVersion {
		instance.EngineVersion = engineVersion

		forgetDefaultParameterGroups(instance)
	}
}

// forgetDefaultParameterGroups drops the default parameter groups of instance,
// so that the one of its engine version is reported.
func forgetDefaultParameterGroups(instance *DBInstance) {
	instance.DBParameterGroups = slices.DeleteFunc(instance.DBParameterGroups, func(s DBParameterGroupStatus) bool {
		return isDefaultParameterGroup(s.DBParameterGroupName)
	})
}

// parameterGroupStatuses returns the parameter group list of an instance that
// uses the group called name, or nil when name is empty.
func parameterGroupStatuses(name string) []DBParameterGroupStatus {
	if name == "" {
		return nil
	}

	return []DBParameterGroupStatus{{DBParameterGroupName: name, ParameterApplyStatus: parameterApplyStatusInSync}}
}

func (m *MemoryStorage) dbParameterGroupArn(name string) string {
	return m.arn(arnTypeParamGroup, name)
}

func cloneParameterGroup(group *DBParameterGroup) *DBParameterGroup {
	clone := *group
	clone.Parameters = slices.Clone(group.Parameters)
	clone.Tags = slices.Clone(group.Tags)

	return &clone
}

func convertToXMLDBParameterGroup(group *DBParameterGroup) XMLDBParameterGroup {
	return XMLDBParameterGroup{
		DBParameterGroupName:   group.DBParameterGroupName,
		DBParameterGroupFamily: group.DBParameterGroupFamily,
		Description:            group.Description,
		DBParameterGroupArn:    group.DBParameterGroupArn,
	}
}

func convertToXMLParameters(params []Parameter) XMLParameters {
	items := make([]XMLParameter, 0, len(params))
	for _, param := range params {
		items = append(items, XMLParameter{
			ParameterName:  param.ParameterName,
			ParameterValue: param.ParameterValue,
			Source:         parameterSourceUser,
			ApplyType:      parameterApplyTypeDynamic,
			IsModifiable:   true,
			ApplyMethod:    param.ApplyMethod,
		})
	}

	return XMLParameters{Items: items}
}

func convertToXMLDBParameterGroupStatuses(statuses []DBParameterGroupStatus) *XMLDBParameterGroupStatuses {
	if len(statuses) == 0 {
		return nil
	}

	items := make([]XMLDBParameterGroupStatus, 0, len(statuses))
	for _, status := range statuses {
		items = append(items, XMLDBParameterGroupStatus(status))
	}

	return &XMLDBParameterGroupStatuses{Items: items}
}

// XML response types.

// XMLCreateDBParameterGroupResponse is the XML response for CreateDBParameterGroup.
type XMLCreateDBParameterGroupResponse struct {
	XMLName          xml.Name            `xml:"CreateDBParameterGroupResponse"`
	Xmlns            string              `xml:"xmlns,attr"`
	DBParameterGroup XMLDBParameterGroup `xml:"CreateDBParameterGroupResult>DBParameterGroup"`
	RequestID        string              `xml:"ResponseMetadata>RequestId"`
}

// XMLDescribeDBParameterGroupsResponse is the XML response for DescribeDBParameterGroups.
type XMLDescribeDBParameterGroupsResponse struct {
	XMLName           xml.Name             `xml:"DescribeDBParameterGroupsResponse"`
	Xmlns             string               `xml:"xmlns,attr"`
	DBParameterGroups XMLDBParameterGroups `xml:"DescribeDBParameterGroupsResult>DBParameterGroups"`
	Marker            string               `xml:"DescribeDBParameterGroupsResult>Marker,omitempty"`
	RequestID         string               `xml:"ResponseMetadata>RequestId"`
}

// XMLModifyDBParameterGroupResponse is the XML response for ModifyDBParameterGroup.
type XMLModifyDBParameterGroupResponse struct {
	XMLName              xml.Name `xml:"ModifyDBParameterGroupResponse"`
	Xmlns                string   `xml:"xmlns,attr"`
	DBParameterGroupName string   `xml:"ModifyDBParameterGroupResult>DBParameterGroupName"`
	RequestID            string   `xml:"ResponseMetadata>RequestId"`
}

// XMLResetDBParameterGroupResponse is the XML response for ResetDBParameterGroup.
type XMLResetDBParameterGroupResponse struct {
	XMLName              xml.Name `xml:"ResetDBParameterGroupResponse"`
	Xmlns                string   `xml:"xmlns,attr"`
	DBParameterGroupName string   `xml:"ResetDBParameterGroupResult>DBParameterGroupName"`
	RequestID            string   `xml:"ResponseMetadata>RequestId"`
}

// XMLDeleteDBParameterGroupResponse is the XML response for DeleteDBParameterGroup.
type XMLDeleteDBParameterGroupResponse struct {
	XMLName   xml.Name `xml:"DeleteDBParameterGroupResponse"`
	Xmlns     string   `xml:"xmlns,attr"`
	RequestID string   `xml:"ResponseMetadata>RequestId"`
}

// XMLDescribeDBParametersResponse is the XML response for DescribeDBParameters.
type XMLDescribeDBParametersResponse struct {
	XMLName    xml.Name      `xml:"DescribeDBParametersResponse"`
	Xmlns      string        `xml:"xmlns,attr"`
	Parameters XMLParameters `xml:"DescribeDBParametersResult>Parameters"`
	Marker     string        `xml:"DescribeDBParametersResult>Marker,omitempty"`
	RequestID  string        `xml:"ResponseMetadata>RequestId"`
}

// XMLDBParameterGroup is the XML representation of a DB parameter group.
type XMLDBParameterGroup struct {
	DBParameterGroupName   string `xml:"DBParameterGroupName"`
	DBParameterGroupFamily string `xml:"DBParameterGroupFamily"`
	Description            string `xml:"Description"`
	DBParameterGroupArn    string `xml:"DBParameterGroupArn,omitempty"`
}

// XMLDBParameterGroups is a list of XML DB parameter groups.
type XMLDBParameterGroups struct {
	Items []XMLDBParameterGroup `xml:"DBParameterGroup"`
}

// XMLParameter is the XML representation of a DB parameter.
type XMLParameter struct {
	ParameterName  string `xml:"ParameterName"`
	ParameterValue string `xml:"ParameterValue"`
	Source         string `xml:"Source"`
	ApplyType      string `xml:"ApplyType"`
	IsModifiable   bool   `xml:"IsModifiable"`
	ApplyMethod    string `xml:"ApplyMethod,omitempty"`
}

// XMLParameters is a list of XML DB parameters.
type XMLParameters struct {
	Items []XMLParameter `xml:"Parameter"`
}

// XMLDBParameterGroupStatus is the status of a DB parameter group on a DB instance.
type XMLDBParameterGroupStatus struct {
	DBParameterGroupName string `xml:"DBParameterGroupName"`
	ParameterApplyStatus string `xml:"ParameterApplyStatus"`
}

// XMLDBParameterGroupStatuses is a list of DB parameter group statuses.
type XMLDBParameterGroupStatuses struct {
	Items []XMLDBParameterGroupStatus `xml:"DBParameterGroup"`
}
