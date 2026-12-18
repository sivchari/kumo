package rds

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"net/http"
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

func missingParameter(w http.ResponseWriter, name string) {
	writeError(w, errMissingParameter, fmt.Sprintf("The request must contain the parameter %s", name), http.StatusBadRequest)
}

// CreateDBSubnetGroup handles the CreateDBSubnetGroup action.
func (s *Service) CreateDBSubnetGroup(w http.ResponseWriter, r *http.Request) {
	var req CreateDBSubnetGroupInput
	if err := readQueryRequest(r, &req); err != nil {
		writeError(w, errInvalidParameterValue, "Failed to parse request body", http.StatusBadRequest)

		return
	}

	switch {
	case req.DBSubnetGroupName == "":
		missingParameter(w, "DBSubnetGroupName")

		return
	case req.DBSubnetGroupDescription == "":
		missingParameter(w, "DBSubnetGroupDescription")

		return
	case len(req.SubnetIDs) == 0:
		missingParameter(w, "SubnetIds")

		return
	case strings.EqualFold(req.DBSubnetGroupName, reservedDBSubnetGroupName):
		writeError(w, errInvalidParameterValue, fmt.Sprintf("The DB subnet group name '%s' is reserved.", req.DBSubnetGroupName), http.StatusBadRequest)

		return
	}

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
// All matching groups are returned in a single page, so Marker and MaxRecords
// are accepted but not applied.
func (s *Service) DescribeDBSubnetGroups(w http.ResponseWriter, r *http.Request) {
	var req DescribeDBSubnetGroupsInput
	if err := readQueryRequest(r, &req); err != nil {
		writeError(w, errInvalidParameterValue, "Failed to parse request body", http.StatusBadRequest)

		return
	}

	groups, err := s.storage.DescribeDBSubnetGroups(r.Context(), req.DBSubnetGroupName)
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

	if err := s.storage.DeleteDBSubnetGroup(r.Context(), req.DBSubnetGroupName); err != nil {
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

// DeleteDBSubnetGroup deletes a subnet group that no DB instance uses.
func (m *MemoryStorage) DeleteDBSubnetGroup(_ context.Context, name string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if _, exists := m.SubnetGroups[name]; !exists {
		return subnetGroupNotFoundError(name)
	}

	var users []string

	for id, instance := range m.Instances {
		if instance.DBSubnetGroupName == name {
			users = append(users, id)
		}
	}

	if len(users) > 0 {
		slices.Sort(users)

		return &Error{
			Code:    errInvalidDBSubnetGroupState,
			Message: fmt.Sprintf("Cannot delete the subnet group '%s' because at least one DB instance: %s is still using it.", name, users[0]),
		}
	}

	delete(m.SubnetGroups, name)

	m.saveLocked()

	return nil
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
