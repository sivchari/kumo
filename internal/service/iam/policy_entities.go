package iam

import (
	"context"
	"net/http"
	"slices"
	"strings"
)

// The values of the EntityFilter and PolicyUsageFilter parameters.
const (
	entityUser                = "User"
	entityRole                = "Role"
	entityGroup               = "Group"
	entityLocalManagedPolicy  = "LocalManagedPolicy"
	entityAWSManagedPolicy    = "AWSManagedPolicy"
	usagePermissionsPolicy    = "PermissionsPolicy"
	usagePermissionsBoundary  = "PermissionsBoundary"
	policyEntitiesScope       = "policy-entities:"
	entityFilterConstraint    = "Member must satisfy enum value set: [User, Role, Group, LocalManagedPolicy, AWSManagedPolicy]"
	policyUsageFilterAccepted = "Member must satisfy enum value set: [PermissionsPolicy, PermissionsBoundary]"
)

// PolicyEntity is a user, role or group that a managed policy applies to.
type PolicyEntity struct {
	Kind string
	Name string
	ID   string
}

// PolicyEntityFilter narrows the entities of a policy; an empty member leaves
// that property open.
type PolicyEntityFilter struct {
	PathPrefix string
	Kind       string
	Usage      string
}

// ListEntitiesForPolicyResponse represents a ListEntitiesForPolicy response.
type ListEntitiesForPolicyResponse struct {
	ListEntitiesForPolicyResult ListEntitiesForPolicyResult `xml:"ListEntitiesForPolicyResult"`
	ResponseMetadata            ResponseMetadata            `xml:"ResponseMetadata"`
}

// ListEntitiesForPolicyResult contains the result of ListEntitiesForPolicy.
type ListEntitiesForPolicyResult struct {
	PolicyGroups Members[PolicyGroup] `xml:"PolicyGroups"`
	PolicyUsers  Members[PolicyUser]  `xml:"PolicyUsers"`
	PolicyRoles  Members[PolicyRole]  `xml:"PolicyRoles"`
	IsTruncated  bool                 `xml:"IsTruncated"`
	Marker       string               `xml:"Marker,omitempty"`
}

// PolicyGroup is a group a policy is attached to.
type PolicyGroup struct {
	GroupName string `xml:"GroupName"`
	GroupID   string `xml:"GroupId"`
}

// PolicyUser is a user a policy applies to.
type PolicyUser struct {
	UserName string `xml:"UserName"`
	UserID   string `xml:"UserId"`
}

// PolicyRole is a role a policy applies to.
type PolicyRole struct {
	RoleName string `xml:"RoleName"`
	RoleID   string `xml:"RoleId"`
}

// ListEntitiesForPolicy lists the entities that have the policy at arn attached
// or as their permissions boundary, ordered by kind and name.
func (s *MemoryStorage) ListEntitiesForPolicy(_ context.Context, arn string, filter PolicyEntityFilter, page PageRequest) ([]PolicyEntity, PageInfo, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if _, customer := s.Policies[arn]; !customer && !awsManagedPolicyPattern.MatchString(arn) {
		return nil, PageInfo{}, noSuchPolicy(arn)
	}

	found := s.policyEntitiesLocked(arn, filter)
	key := func(e PolicyEntity) string { return e.Kind + "/" + e.Name }

	slices.SortFunc(found, func(a, b PolicyEntity) int { return strings.Compare(key(a), key(b)) })

	scope := strings.Join([]string{policyEntitiesScope + arn, filter.PathPrefix, filter.Kind, filter.Usage}, " ")

	return paginate(found, key, scope, page, false)
}

// policyEntitiesLocked collects the entities of the policy at arn that pass the
// filter; the caller must hold s.mu.
func (s *MemoryStorage) policyEntitiesLocked(arn string, filter PolicyEntityFilter) []PolicyEntity {
	var found []PolicyEntity

	add := func(entity PolicyEntity, path string, attached []AttachedPolicy, boundary *PermissionsBoundary) {
		isAttached := attachmentIndex(attached, arn) >= 0
		isBoundary := boundary != nil && boundary.PermissionsBoundaryArn == arn

		switch {
		case filter.Kind != "" && filter.Kind != entity.Kind:
		case !strings.HasPrefix(path, filter.PathPrefix):
		case filter.Usage == usagePermissionsPolicy && !isAttached:
		case filter.Usage == usagePermissionsBoundary && !isBoundary:
		case isAttached || isBoundary:
			found = append(found, entity)
		}
	}

	for _, u := range s.Users {
		add(PolicyEntity{Kind: entityUser, Name: u.UserName, ID: u.UserID}, u.Path, u.AttachedPolicies, u.PermissionsBoundary)
	}

	for _, r := range s.Roles {
		add(PolicyEntity{Kind: entityRole, Name: r.RoleName, ID: r.RoleID}, r.Path, r.AttachedPolicies, r.PermissionsBoundary)
	}

	for _, g := range s.Groups {
		add(PolicyEntity{Kind: entityGroup, Name: g.GroupName, ID: g.GroupID}, g.Path, g.AttachedPolicies, nil)
	}

	return found
}

// ListEntitiesForPolicy handles the ListEntitiesForPolicy action.
func (s *Service) ListEntitiesForPolicy(w http.ResponseWriter, r *http.Request) {
	arn := getFormValue(r, "PolicyArn")
	filter := PolicyEntityFilter{
		PathPrefix: getFormValue(r, "PathPrefix"),
		Kind:       getFormValue(r, "EntityFilter"),
		Usage:      getFormValue(r, "PolicyUsageFilter"),
	}
	page, pageErr := pageRequestFrom(r)

	if !checkParams(w,
		validatePolicyArn(arn),
		validatePathPrefix(filter.PathPrefix),
		validateEntityFilter(filter.Kind),
		validatePolicyUsageFilter(filter.Usage),
		pageErr,
	) {
		return
	}

	entities, info, err := s.storage.ListEntitiesForPolicy(r.Context(), arn, filter, page)
	if err != nil {
		handleIAMError(w, err)

		return
	}

	result := ListEntitiesForPolicyResult{IsTruncated: info.IsTruncated, Marker: info.Marker}

	for _, e := range entities {
		switch e.Kind {
		case entityUser:
			result.PolicyUsers.Items = append(result.PolicyUsers.Items, PolicyUser{UserName: e.Name, UserID: e.ID})
		case entityRole:
			result.PolicyRoles.Items = append(result.PolicyRoles.Items, PolicyRole{RoleName: e.Name, RoleID: e.ID})
		case entityGroup:
			result.PolicyGroups.Items = append(result.PolicyGroups.Items, PolicyGroup{GroupName: e.Name, GroupID: e.ID})
		}
	}

	writeIAMXMLResponse(w, ListEntitiesForPolicyResponse{ListEntitiesForPolicyResult: result, ResponseMetadata: newMetadata()})
}

// validateEntityFilter accepts the entity types the API names; kumo has no
// entities of the two managed policy types.
func validateEntityFilter(value string) *Error {
	switch value {
	case "", entityUser, entityRole, entityGroup, entityLocalManagedPolicy, entityAWSManagedPolicy:
		return nil
	}

	return validationFailure("EntityFilter", value, entityFilterConstraint)
}

func validatePolicyUsageFilter(value string) *Error {
	switch value {
	case "", usagePermissionsPolicy, usagePermissionsBoundary:
		return nil
	}

	return validationFailure("PolicyUsageFilter", value, policyUsageFilterAccepted)
}
