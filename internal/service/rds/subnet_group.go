package rds

import (
	"context"
	"encoding/base64"
	"encoding/xml"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"

	"github.com/google/uuid"
)

// ErrSubnetResolverNotConfigured is returned when a subnet group is created or
// modified before a SubnetResolver has been wired in.
var ErrSubnetResolverNotConfigured = errors.New("rds: subnet resolver is not configured")

// SubnetInfo describes a subnet known to the VPC layer.
type SubnetInfo struct {
	ID               string
	VpcID            string
	AvailabilityZone string
}

// SubnetNotFoundError reports a subnet ID that the VPC layer does not know.
type SubnetNotFoundError struct {
	ID string
}

// Error implements the error interface.
func (e *SubnetNotFoundError) Error() string {
	return fmt.Sprintf("rds: subnet %s not found", e.ID)
}

// SubnetResolver looks up subnets in the VPC layer.
type SubnetResolver interface {
	// ResolveSubnets returns the subnets for ids in the same order. It returns
	// a *SubnetNotFoundError for the first ID that does not exist.
	ResolveSubnets(ctx context.Context, ids []string) ([]SubnetInfo, error)
}

// SetSubnetResolver sets the resolver used to validate DB subnet group subnets.
func (s *Service) SetSubnetResolver(resolver SubnetResolver) {
	s.subnets = resolver
}

// resolveSubnetGroupSubnets validates ids against the VPC layer and returns the
// VPC and subnet snapshots to store on the group.
func (s *Service) resolveSubnetGroupSubnets(ctx context.Context, ids []string) (string, []Subnet, error) {
	if s.subnets == nil {
		return "", nil, ErrSubnetResolverNotConfigured
	}

	ids = uniqueStrings(ids)

	infos, err := s.subnets.ResolveSubnets(ctx, ids)
	if err != nil {
		var notFound *SubnetNotFoundError
		if errors.As(err, &notFound) {
			return "", nil, &Error{
				Code:    errInvalidParameterValue,
				Message: fmt.Sprintf("The subnet ID '%s' does not exist", notFound.ID),
			}
		}

		return "", nil, fmt.Errorf("failed to resolve subnets: %w", err)
	}

	return validateSubnetGroupSubnets(infos)
}

func uniqueStrings(values []string) []string {
	seen := make(map[string]struct{}, len(values))
	out := make([]string, 0, len(values))

	for _, v := range values {
		if _, dup := seen[v]; dup {
			continue
		}

		seen[v] = struct{}{}

		out = append(out, v)
	}

	return out
}

// validateSubnetGroupSubnets checks that infos share one VPC and span at least
// minSubnetGroupAZs availability zones, and returns the VPC ID and the subnets
// as stored on the group.
func validateSubnetGroupSubnets(infos []SubnetInfo) (string, []Subnet, error) {
	vpcs := make(map[string]struct{})
	zones := make(map[string]struct{})
	subnets := make([]Subnet, 0, len(infos))

	for _, info := range infos {
		vpcs[info.VpcID] = struct{}{}
		zones[info.AvailabilityZone] = struct{}{}

		subnets = append(subnets, Subnet{
			SubnetIdentifier:       info.ID,
			SubnetAvailabilityZone: info.AvailabilityZone,
			SubnetStatus:           subnetStatusActive,
		})
	}

	if len(vpcs) > 1 {
		return "", nil, &Error{
			Code:    errInvalidSubnet,
			Message: fmt.Sprintf("The subnets must all be in the same VPC. Found subnets in VPCs: %s.", strings.Join(sortedKeys(vpcs), ", ")),
		}
	}

	if len(zones) < minSubnetGroupAZs {
		return "", nil, &Error{
			Code: errDBSubnetGroupDoesNotCoverAZs,
			Message: fmt.Sprintf(
				"The DB subnet group doesn't meet Availability Zone (AZ) coverage requirement. Current AZ coverage: %s. Add subnets to cover at least %d AZs.",
				strings.Join(sortedKeys(zones), ", "), minSubnetGroupAZs,
			),
		}
	}

	return infos[0].VpcID, subnets, nil
}

func sortedKeys(set map[string]struct{}) []string {
	keys := make([]string, 0, len(set))
	for key := range set {
		keys = append(keys, key)
	}

	slices.Sort(keys)

	return keys
}

// subnetGroupNamePattern is the character set AWS allows in a DB subnet group
// name: it starts with a letter and continues with letters, numbers, periods,
// underscores, spaces or hyphens.
var subnetGroupNamePattern = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9._ -]*$`)

// normalizeSubnetGroupName returns the form in which AWS stores and matches DB
// subnet group names, which is lowercase.
func normalizeSubnetGroupName(name string) string {
	return strings.ToLower(name)
}

// validateSubnetGroupName checks name against the CreateDBSubnetGroup
// constraints. It returns an InvalidParameterValue error when name is too long,
// uses characters AWS does not allow, or is the reserved name "default".
func validateSubnetGroupName(name string) error {
	switch {
	case len(name) > maxSubnetGroupNameLength || !subnetGroupNamePattern.MatchString(name):
		return &Error{
			Code: errInvalidParameterValue,
			Message: fmt.Sprintf(
				"The parameter DBSubnetGroupName is not a valid identifier. It must start with a letter and contain no more than %d letters, numbers, periods, underscores, spaces, or hyphens.",
				maxSubnetGroupNameLength,
			),
		}
	case normalizeSubnetGroupName(name) == reservedDBSubnetGroupName:
		return &Error{
			Code:    errInvalidParameterValue,
			Message: fmt.Sprintf("The DB subnet group name '%s' is reserved.", name),
		}
	default:
		return nil
	}
}

func missingParameterError(name string) error {
	return &Error{
		Code:    errMissingParameter,
		Message: fmt.Sprintf("The request must contain the parameter %s", name),
	}
}

func missingParameter(w http.ResponseWriter, name string) {
	handleError(w, missingParameterError(name))
}

// validateCreateDBSubnetGroupInput checks the required parameters and the name
// of a CreateDBSubnetGroup request.
func validateCreateDBSubnetGroupInput(req *CreateDBSubnetGroupInput) error {
	switch {
	case req.DBSubnetGroupName == "":
		return missingParameterError("DBSubnetGroupName")
	case req.DBSubnetGroupDescription == "":
		return missingParameterError("DBSubnetGroupDescription")
	case len(req.SubnetIDs) == 0:
		return missingParameterError("SubnetIds")
	}

	return validateSubnetGroupName(req.DBSubnetGroupName)
}

// CreateDBSubnetGroup handles the CreateDBSubnetGroup action.
func (s *Service) CreateDBSubnetGroup(w http.ResponseWriter, r *http.Request) {
	var req CreateDBSubnetGroupInput
	if err := readQueryRequest(r, &req); err != nil {
		writeError(w, errInvalidParameterValue, "Failed to parse request body", http.StatusBadRequest)

		return
	}

	if err := validateCreateDBSubnetGroupInput(&req); err != nil {
		handleError(w, err)

		return
	}

	req.DBSubnetGroupName = normalizeSubnetGroupName(req.DBSubnetGroupName)

	// Existence is checked before subnet validation, as AWS reports the
	// conflict first; the storage layer re-checks under its lock.
	if _, err := s.storage.DescribeDBSubnetGroups(r.Context(), req.DBSubnetGroupName); err == nil {
		handleError(w, subnetGroupExistsError(req.DBSubnetGroupName))

		return
	}

	vpcID, subnets, err := s.resolveSubnetGroupSubnets(r.Context(), req.SubnetIDs)
	if err != nil {
		handleError(w, err)

		return
	}

	group, err := s.storage.CreateDBSubnetGroup(r.Context(), &DBSubnetGroup{
		DBSubnetGroupName:        req.DBSubnetGroupName,
		DBSubnetGroupDescription: req.DBSubnetGroupDescription,
		VpcID:                    vpcID,
		Subnets:                  subnets,
		Tags:                     req.Tags,
	})
	if err != nil {
		handleError(w, err)

		return
	}

	writeXMLResponse(w, XMLCreateDBSubnetGroupResponse{
		Xmlns:         rdsXMLNS,
		DBSubnetGroup: convertToXMLDBSubnetGroup(group),
		RequestID:     uuid.New().String(),
	})
}

// DescribeDBSubnetGroups handles the DescribeDBSubnetGroups action.
//
// Groups are returned ordered by name, at most MaxRecords per page; Marker
// continues after the last group of the previous page.
func (s *Service) DescribeDBSubnetGroups(w http.ResponseWriter, r *http.Request) {
	var req DescribeDBSubnetGroupsInput
	if err := readQueryRequest(r, &req); err != nil {
		writeError(w, errInvalidParameterValue, "Failed to parse request body", http.StatusBadRequest)

		return
	}

	maxRecords, err := resolveMaxRecords(req.MaxRecords)
	if err != nil {
		handleError(w, err)

		return
	}

	groups, err := s.storage.DescribeDBSubnetGroups(r.Context(), normalizeSubnetGroupName(req.DBSubnetGroupName))
	if err != nil {
		handleError(w, err)

		return
	}

	groups, nextMarker, err := pageSubnetGroups(groups, maxRecords, req.Marker)
	if err != nil {
		handleError(w, err)

		return
	}

	items := make([]XMLDBSubnetGroup, 0, len(groups))
	for i := range groups {
		items = append(items, convertToXMLDBSubnetGroup(&groups[i]))
	}

	writeXMLResponse(w, XMLDescribeDBSubnetGroupsResponse{
		Xmlns:          rdsXMLNS,
		DBSubnetGroups: XMLDBSubnetGroups{Items: items},
		Marker:         nextMarker,
		RequestID:      uuid.New().String(),
	})
}

// ModifyDBSubnetGroup handles the ModifyDBSubnetGroup action.
func (s *Service) ModifyDBSubnetGroup(w http.ResponseWriter, r *http.Request) {
	var req ModifyDBSubnetGroupInput
	if err := readQueryRequest(r, &req); err != nil {
		writeError(w, errInvalidParameterValue, "Failed to parse request body", http.StatusBadRequest)

		return
	}

	switch {
	case req.DBSubnetGroupName == "":
		missingParameter(w, "DBSubnetGroupName")

		return
	case len(req.SubnetIDs) == 0:
		missingParameter(w, "SubnetIds")

		return
	}

	req.DBSubnetGroupName = normalizeSubnetGroupName(req.DBSubnetGroupName)

	if _, err := s.storage.DescribeDBSubnetGroups(r.Context(), req.DBSubnetGroupName); err != nil {
		handleError(w, err)

		return
	}

	vpcID, subnets, err := s.resolveSubnetGroupSubnets(r.Context(), req.SubnetIDs)
	if err != nil {
		handleError(w, err)

		return
	}

	group, err := s.storage.ModifyDBSubnetGroup(r.Context(), req.DBSubnetGroupName, req.DBSubnetGroupDescription, vpcID, subnets)
	if err != nil {
		handleError(w, err)

		return
	}

	writeXMLResponse(w, XMLModifyDBSubnetGroupResponse{
		Xmlns:         rdsXMLNS,
		DBSubnetGroup: convertToXMLDBSubnetGroup(group),
		RequestID:     uuid.New().String(),
	})
}

// DeleteDBSubnetGroup handles the DeleteDBSubnetGroup action.
func (s *Service) DeleteDBSubnetGroup(w http.ResponseWriter, r *http.Request) {
	var req DeleteDBSubnetGroupInput
	if err := readQueryRequest(r, &req); err != nil {
		writeError(w, errInvalidParameterValue, "Failed to parse request body", http.StatusBadRequest)

		return
	}

	if req.DBSubnetGroupName == "" {
		missingParameter(w, "DBSubnetGroupName")

		return
	}

	if err := s.storage.DeleteDBSubnetGroup(r.Context(), normalizeSubnetGroupName(req.DBSubnetGroupName)); err != nil {
		handleError(w, err)

		return
	}

	writeXMLResponse(w, XMLDeleteDBSubnetGroupResponse{
		Xmlns:     rdsXMLNS,
		RequestID: uuid.New().String(),
	})
}

func subnetGroupExistsError(name string) error {
	return &Error{
		Code:    errDBSubnetGroupAlreadyExists,
		Message: fmt.Sprintf("The DB subnet group '%s' already exists.", name),
	}
}

func subnetGroupNotFoundError(name string) error {
	return &Error{
		Code:    errDBSubnetGroupNotFound,
		Message: fmt.Sprintf("DB Subnet group '%s' not found.", name),
	}
}

// CreateDBSubnetGroup stores a new DB subnet group.
func (m *MemoryStorage) CreateDBSubnetGroup(_ context.Context, group *DBSubnetGroup) (*DBSubnetGroup, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if _, exists := m.SubnetGroups[group.DBSubnetGroupName]; exists {
		return nil, subnetGroupExistsError(group.DBSubnetGroupName)
	}

	stored := cloneSubnetGroup(group)
	stored.SubnetGroupStatus = subnetGroupStatusComplete
	stored.DBSubnetGroupArn = m.dbSubnetGroupArn(group.DBSubnetGroupName)
	stored.SupportedNetworkTypes = []string{networkTypeIPv4}
	m.SubnetGroups[stored.DBSubnetGroupName] = stored

	m.saveLocked()

	return cloneSubnetGroup(stored), nil
}

// DescribeDBSubnetGroups returns the named subnet group, or all groups ordered
// by name when name is empty.
func (m *MemoryStorage) DescribeDBSubnetGroups(_ context.Context, name string) ([]DBSubnetGroup, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	if name != "" {
		group, exists := m.SubnetGroups[name]
		if !exists {
			return nil, subnetGroupNotFoundError(name)
		}

		return []DBSubnetGroup{*cloneSubnetGroup(group)}, nil
	}

	names := make([]string, 0, len(m.SubnetGroups))
	for groupName := range m.SubnetGroups {
		names = append(names, groupName)
	}

	slices.Sort(names)

	groups := make([]DBSubnetGroup, 0, len(names))
	for _, groupName := range names {
		groups = append(groups, *cloneSubnetGroup(m.SubnetGroups[groupName]))
	}

	return groups, nil
}

// ModifyDBSubnetGroup replaces the subnets of a group and, when description is
// not empty, its description.
func (m *MemoryStorage) ModifyDBSubnetGroup(_ context.Context, name, description, vpcID string, subnets []Subnet) (*DBSubnetGroup, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	group, exists := m.SubnetGroups[name]
	if !exists {
		return nil, subnetGroupNotFoundError(name)
	}

	if description != "" {
		group.DBSubnetGroupDescription = description
	}

	group.VpcID = vpcID
	group.Subnets = slices.Clone(subnets)

	m.saveLocked()

	return cloneSubnetGroup(group), nil
}

// DeleteDBSubnetGroup deletes a subnet group that no DB instance or DB cluster
// uses.
func (m *MemoryStorage) DeleteDBSubnetGroup(_ context.Context, name string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if _, exists := m.SubnetGroups[name]; !exists {
		return subnetGroupNotFoundError(name)
	}

	if user := m.subnetGroupUserLocked(name); user != "" {
		return &Error{
			Code:    errInvalidDBSubnetGroupState,
			Message: fmt.Sprintf("Cannot delete the subnet group '%s' because at least one %s is still using it.", name, user),
		}
	}

	delete(m.SubnetGroups, name)

	m.saveLocked()

	return nil
}

// subnetGroupUserLocked describes the first DB instance, or failing that the
// first DB cluster by identifier, that uses the group name, or returns "" when
// nothing does. The caller must hold m.mu.
func (m *MemoryStorage) subnetGroupUserLocked(name string) string {
	var instances, clusters []string

	for id, instance := range m.Instances {
		if instance.DBSubnetGroupName == name {
			instances = append(instances, id)
		}
	}

	for id, cluster := range m.Clusters {
		if cluster.DBSubnetGroupName == name {
			clusters = append(clusters, id)
		}
	}

	switch {
	case len(instances) > 0:
		return "DB instance: " + slices.Min(instances)
	case len(clusters) > 0:
		return "DB cluster: " + slices.Min(clusters)
	default:
		return ""
	}
}

// resolveMaxRecords returns the page size for a Describe request, applying the
// default and rejecting values outside the AWS limits.
func resolveMaxRecords(maxRecords *int32) (int, error) {
	if maxRecords == nil {
		return defaultMaxRecords, nil
	}

	if *maxRecords < minMaxRecords || *maxRecords > defaultMaxRecords {
		return 0, &Error{
			Code:    errInvalidParameterValue,
			Message: fmt.Sprintf("Invalid value %d for MaxRecords. Must be between %d and %d.", *maxRecords, minMaxRecords, defaultMaxRecords),
		}
	}

	return int(*maxRecords), nil
}

// pageSubnetGroups returns the page of groups, which must be ordered by name,
// that follows marker and the marker for the next page, or "" on the last page.
func pageSubnetGroups(groups []DBSubnetGroup, maxRecords int, marker string) ([]DBSubnetGroup, string, error) {
	return pageByName(groups, func(g DBSubnetGroup) string { return g.DBSubnetGroupName }, maxRecords, marker)
}

// pageByName returns the page of items, which must be ordered by name, that
// follows marker and the marker for the next page, or "" on the last page. The
// marker encodes the name of the last item returned, so a page stays stable when
// items are created or deleted between requests.
func pageByName[T any](items []T, nameOf func(T) string, maxRecords int, marker string) ([]T, string, error) {
	if marker != "" {
		decoded, err := base64.RawURLEncoding.DecodeString(marker)
		if err != nil {
			return nil, "", &Error{
				Code:    errInvalidParameterValue,
				Message: "Invalid Marker.",
			}
		}

		last := string(decoded)

		start, _ := slices.BinarySearchFunc(items, last, func(item T, name string) int {
			return strings.Compare(nameOf(item), name)
		})
		// A marker naming an existing item resumes after it.
		if start < len(items) && nameOf(items[start]) == last {
			start++
		}

		items = items[start:]
	}

	if len(items) <= maxRecords {
		return items, "", nil
	}

	items = items[:maxRecords]

	return items, base64.RawURLEncoding.EncodeToString([]byte(nameOf(items[maxRecords-1]))), nil
}

func (m *MemoryStorage) dbSubnetGroupArn(name string) string {
	return m.arn(arnTypeSubnetGroup, name)
}

func cloneSubnetGroup(group *DBSubnetGroup) *DBSubnetGroup {
	clone := *group
	clone.Subnets = slices.Clone(group.Subnets)
	clone.SupportedNetworkTypes = slices.Clone(group.SupportedNetworkTypes)
	clone.Tags = slices.Clone(group.Tags)

	return &clone
}

func convertToXMLDBSubnetGroup(group *DBSubnetGroup) XMLDBSubnetGroup {
	subnets := make([]XMLSubnet, 0, len(group.Subnets))
	for _, subnet := range group.Subnets {
		subnets = append(subnets, XMLSubnet{
			SubnetIdentifier:       subnet.SubnetIdentifier,
			SubnetAvailabilityZone: XMLSubnetAvailabilityZone{Name: subnet.SubnetAvailabilityZone},
			SubnetStatus:           subnet.SubnetStatus,
		})
	}

	return XMLDBSubnetGroup{
		DBSubnetGroupName:        group.DBSubnetGroupName,
		DBSubnetGroupDescription: group.DBSubnetGroupDescription,
		VpcID:                    group.VpcID,
		SubnetGroupStatus:        group.SubnetGroupStatus,
		Subnets:                  XMLSubnets{Items: subnets},
		DBSubnetGroupArn:         group.DBSubnetGroupArn,
		SupportedNetworkTypes:    XMLStringMembers{Items: group.SupportedNetworkTypes},
	}
}

// XML response types.

// XMLCreateDBSubnetGroupResponse is the XML response for CreateDBSubnetGroup.
type XMLCreateDBSubnetGroupResponse struct {
	XMLName       xml.Name         `xml:"CreateDBSubnetGroupResponse"`
	Xmlns         string           `xml:"xmlns,attr"`
	DBSubnetGroup XMLDBSubnetGroup `xml:"CreateDBSubnetGroupResult>DBSubnetGroup"`
	RequestID     string           `xml:"ResponseMetadata>RequestId"`
}

// XMLDescribeDBSubnetGroupsResponse is the XML response for DescribeDBSubnetGroups.
type XMLDescribeDBSubnetGroupsResponse struct {
	XMLName        xml.Name          `xml:"DescribeDBSubnetGroupsResponse"`
	Xmlns          string            `xml:"xmlns,attr"`
	DBSubnetGroups XMLDBSubnetGroups `xml:"DescribeDBSubnetGroupsResult>DBSubnetGroups"`
	Marker         string            `xml:"DescribeDBSubnetGroupsResult>Marker,omitempty"`
	RequestID      string            `xml:"ResponseMetadata>RequestId"`
}

// XMLModifyDBSubnetGroupResponse is the XML response for ModifyDBSubnetGroup.
type XMLModifyDBSubnetGroupResponse struct {
	XMLName       xml.Name         `xml:"ModifyDBSubnetGroupResponse"`
	Xmlns         string           `xml:"xmlns,attr"`
	DBSubnetGroup XMLDBSubnetGroup `xml:"ModifyDBSubnetGroupResult>DBSubnetGroup"`
	RequestID     string           `xml:"ResponseMetadata>RequestId"`
}

// XMLDeleteDBSubnetGroupResponse is the XML response for DeleteDBSubnetGroup.
type XMLDeleteDBSubnetGroupResponse struct {
	XMLName   xml.Name `xml:"DeleteDBSubnetGroupResponse"`
	Xmlns     string   `xml:"xmlns,attr"`
	RequestID string   `xml:"ResponseMetadata>RequestId"`
}

// XMLDBSubnetGroup is the XML representation of a DB subnet group.
type XMLDBSubnetGroup struct {
	DBSubnetGroupName        string           `xml:"DBSubnetGroupName"`
	DBSubnetGroupDescription string           `xml:"DBSubnetGroupDescription"`
	VpcID                    string           `xml:"VpcId"`
	SubnetGroupStatus        string           `xml:"SubnetGroupStatus"`
	Subnets                  XMLSubnets       `xml:"Subnets"`
	DBSubnetGroupArn         string           `xml:"DBSubnetGroupArn,omitempty"`
	SupportedNetworkTypes    XMLStringMembers `xml:"SupportedNetworkTypes"`
}

// XMLDBSubnetGroups is a list of XML DB subnet groups.
type XMLDBSubnetGroups struct {
	Items []XMLDBSubnetGroup `xml:"DBSubnetGroup"`
}

// XMLSubnets is a list of XML subnets.
type XMLSubnets struct {
	Items []XMLSubnet `xml:"Subnet"`
}

// XMLSubnet is the XML representation of a subnet in a DB subnet group.
type XMLSubnet struct {
	SubnetIdentifier       string                    `xml:"SubnetIdentifier"`
	SubnetAvailabilityZone XMLSubnetAvailabilityZone `xml:"SubnetAvailabilityZone"`
	SubnetStatus           string                    `xml:"SubnetStatus"`
}

// XMLSubnetAvailabilityZone is the availability zone of a subnet.
type XMLSubnetAvailabilityZone struct {
	Name string `xml:"Name"`
}

// XMLStringMembers is a list of strings serialized as member elements.
type XMLStringMembers struct {
	Items []string `xml:"member"`
}
