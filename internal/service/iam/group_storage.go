package iam

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strings"
	"time"
)

const (
	maxGroupsPerAccount        = 300
	maxGroupsPerUser           = 10
	maxManagedPoliciesPerGroup = 10
	maxManagedPoliciesPerUser  = 10
	maxManagedPoliciesPerRole  = 20

	groupMembersScope          = "group-members:"
	groupsScope                = "groups"
	userGroupsScope            = "user-groups:"
	groupPoliciesScope         = "group-policies:"
	attachedGroupPoliciesScope = "group-attached-policies:"
)

// groupKey returns the identity of a group: IAM names are unique within an
// account regardless of case.
func groupKey(name string) string {
	return strings.ToLower(name)
}

func noSuchGroup(name string) *Error {
	return &Error{Code: errNoSuchEntity, Message: fmt.Sprintf("The group with name %s cannot be found.", name)}
}

func noSuchUser(name string) *Error {
	return &Error{Code: errNoSuchEntity, Message: fmt.Sprintf("The user with name %s cannot be found.", name)}
}

func noSuchRole(name string) *Error {
	return &Error{Code: errNoSuchEntity, Message: fmt.Sprintf("The role with name %s cannot be found.", name)}
}

// copyGroup returns a Group that shares no mutable state with g.
func copyGroup(g *Group) Group {
	out := *g
	out.Members = slices.Clone(g.Members)
	out.AttachedPolicies = slices.Clone(g.AttachedPolicies)
	out.InlinePolicies = maps.Clone(g.InlinePolicies)

	return out
}

// groupLocked looks a group up by name; the caller must hold s.mu.
func (s *MemoryStorage) groupLocked(name string) (*Group, error) {
	g, ok := s.Groups[groupKey(name)]
	if !ok {
		return nil, noSuchGroup(name)
	}

	return g, nil
}

// sortedGroupsLocked returns the groups ordered by key; the caller must hold s.mu.
func (s *MemoryStorage) sortedGroupsLocked() []*Group {
	groups := make([]*Group, 0, len(s.Groups))
	for _, g := range s.Groups {
		groups = append(groups, g)
	}

	sort.Slice(groups, func(i, j int) bool { return groupKey(groups[i].GroupName) < groupKey(groups[j].GroupName) })

	return groups
}

// groupsOfUserLocked returns the groups that hold userName, ordered by key; the
// caller must hold s.mu.
func (s *MemoryStorage) groupsOfUserLocked(userName string) []*Group {
	var out []*Group

	for _, g := range s.sortedGroupsLocked() {
		if slices.Contains(g.Members, userName) {
			out = append(out, g)
		}
	}

	return out
}

// groupValues copies groups into the values reported to callers.
func groupValues(groups []*Group) []Group {
	out := make([]Group, 0, len(groups))
	for _, g := range groups {
		out = append(out, copyGroup(g))
	}

	return out
}

// CreateGroup creates a new IAM group.
func (s *MemoryStorage) CreateGroup(_ context.Context, groupName, path string) (*Group, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	key := groupKey(groupName)
	if _, exists := s.Groups[key]; exists {
		return nil, &Error{
			Code:    errEntityAlreadyExists,
			Message: fmt.Sprintf("Group with name %s already exists.", groupName),
		}
	}

	if len(s.Groups) >= maxGroupsPerAccount {
		return nil, &Error{
			Code:    errLimitExceeded,
			Message: fmt.Sprintf("Cannot exceed quota for GroupsPerAccount: %d", maxGroupsPerAccount),
		}
	}

	if path == "" {
		path = defaultPath
	}

	group := &Group{
		Path:       path,
		GroupName:  groupName,
		GroupID:    generateID("AGPA"),
		Arn:        fmt.Sprintf("arn:aws:iam::%s:group%s%s", s.accountID, path, groupName),
		CreateDate: time.Now().UTC(),
	}
	s.Groups[key] = group

	s.saveLocked()

	out := copyGroup(group)

	return &out, nil
}

// UpdateGroup renames a group or moves it to another path; a nil value leaves
// that part unchanged. A group may take another spelling of its own name.
func (s *MemoryStorage) UpdateGroup(_ context.Context, groupName string, newPath, newGroupName *string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	group, err := s.groupLocked(groupName)
	if err != nil {
		return err
	}

	name, path := group.GroupName, group.Path

	if newGroupName != nil {
		name = *newGroupName
	}

	if newPath != nil {
		path = *newPath
	}

	key, newKey := groupKey(group.GroupName), groupKey(name)
	if _, exists := s.Groups[newKey]; exists && newKey != key {
		return &Error{
			Code:    errEntityAlreadyExists,
			Message: fmt.Sprintf("Group with name %s already exists.", name),
		}
	}

	group.GroupName = name
	group.Path = path
	group.Arn = fmt.Sprintf("arn:aws:iam::%s:group%s%s", s.accountID, path, name)

	delete(s.Groups, key)
	s.Groups[newKey] = group

	s.saveLocked()

	return nil
}

// DeleteGroup deletes a group that holds no users and no policies.
func (s *MemoryStorage) DeleteGroup(_ context.Context, groupName string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	group, err := s.groupLocked(groupName)
	if err != nil {
		return err
	}

	switch {
	case len(group.Members) > 0:
		return &Error{Code: errDeleteConflict, Message: "Cannot delete entity, must remove users from group first."}
	case len(group.InlinePolicies) > 0:
		return &Error{Code: errDeleteConflict, Message: msgDeletePoliciesFirst}
	case len(group.AttachedPolicies) > 0:
		return &Error{Code: errDeleteConflict, Message: msgDetachPoliciesFirst}
	}

	delete(s.Groups, groupKey(groupName))

	s.saveLocked()

	return nil
}

// GetGroup returns a group together with one page of its member users.
func (s *MemoryStorage) GetGroup(_ context.Context, groupName string, page PageRequest) (*GroupMembership, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	group, err := s.groupLocked(groupName)
	if err != nil {
		return nil, err
	}

	// A member whose user record is gone is skipped rather than reported half-filled.
	users := make([]User, 0, len(group.Members))

	for _, name := range group.Members {
		if user, ok := s.Users[name]; ok {
			users = append(users, *copyUser(user))
		}
	}

	sort.Slice(users, func(i, j int) bool { return users[i].UserName < users[j].UserName })

	users, info, err := paginate(users, func(u User) string { return u.UserName }, groupMembersScope+groupKey(groupName), page, false)
	if err != nil {
		return nil, err
	}

	return &GroupMembership{Group: copyGroup(group), Users: users, PageInfo: info}, nil
}

// ListGroups lists the groups whose path starts with pathPrefix.
func (s *MemoryStorage) ListGroups(_ context.Context, pathPrefix string, page PageRequest) ([]Group, PageInfo, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if pathPrefix == "" {
		pathPrefix = defaultPath
	}

	var matched []*Group

	for _, g := range s.sortedGroupsLocked() {
		if strings.HasPrefix(g.Path, pathPrefix) {
			matched = append(matched, g)
		}
	}

	return paginateGroups(matched, groupsScope, page)
}

// paginateGroups cuts one page out of groups, which must be sorted by key.
func paginateGroups(groups []*Group, scope string, page PageRequest) ([]Group, PageInfo, error) {
	paged, info, err := paginate(groups, func(g *Group) string { return groupKey(g.GroupName) }, scope, page, false)
	if err != nil {
		return nil, PageInfo{}, err
	}

	return groupValues(paged), info, nil
}

// AddUserToGroup makes userName a member of the group. Adding a user that is
// already a member changes nothing.
func (s *MemoryStorage) AddUserToGroup(_ context.Context, groupName, userName string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	group, err := s.groupLocked(groupName)
	if err != nil {
		return err
	}

	key, _, err := s.userLocked(userName)
	if err != nil {
		return err
	}

	if slices.Contains(group.Members, key) {
		return nil
	}

	if len(s.groupsOfUserLocked(key)) >= maxGroupsPerUser {
		return &Error{
			Code:    errLimitExceeded,
			Message: fmt.Sprintf("Cannot exceed quota for GroupsPerUser: %d", maxGroupsPerUser),
		}
	}

	group.Members = append(group.Members, key)

	s.saveLocked()

	return nil
}

// RemoveUserFromGroup removes userName from the group. Removing a user that is
// not a member changes nothing.
func (s *MemoryStorage) RemoveUserFromGroup(_ context.Context, groupName, userName string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	// The user is resolved first so an unknown user is reported even when the
	// group does not exist either.
	key, _, err := s.userLocked(userName)
	if err != nil {
		return err
	}

	group, err := s.groupLocked(groupName)
	if err != nil {
		return err
	}

	if i := slices.Index(group.Members, key); i >= 0 {
		group.Members = slices.Delete(group.Members, i, i+1)

		s.saveLocked()
	}

	return nil
}

// ListGroupsForUser lists the groups that userName belongs to.
func (s *MemoryStorage) ListGroupsForUser(_ context.Context, userName string, page PageRequest) ([]Group, PageInfo, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	key, _, err := s.userLocked(userName)
	if err != nil {
		return nil, PageInfo{}, err
	}

	return paginateGroups(s.groupsOfUserLocked(key), userGroupsScope+key, page)
}

// AttachGroupPolicy attaches a managed policy to a group. Attaching a policy
// that is already attached changes nothing.
func (s *MemoryStorage) AttachGroupPolicy(_ context.Context, groupName, policyArn string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	group, err := s.groupLocked(groupName)
	if err != nil {
		return err
	}

	return s.attachLocked(&group.AttachedPolicies, policyArn, "PoliciesPerGroup", maxManagedPoliciesPerGroup, policyNotAttachable(policyArn))
}

// policiesQuotaExceeded refuses one more managed policy on an identity.
func policiesQuotaExceeded(quota string, limit int) *Error {
	return &Error{Code: errLimitExceeded, Message: fmt.Sprintf("Cannot exceed quota for %s: %d", quota, limit)}
}

// DetachGroupPolicy detaches a managed policy from a group.
func (s *MemoryStorage) DetachGroupPolicy(_ context.Context, groupName, policyArn string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	group, err := s.groupLocked(groupName)
	if err != nil {
		return err
	}

	notFound := &Error{Code: errNoSuchEntity, Message: fmt.Sprintf("Policy %s was not found.", policyArn)}

	return s.detachLocked(&group.AttachedPolicies, policyArn, notFound, notFound)
}

// ListAttachedGroupPolicies lists the managed policies attached to a group
// whose path starts with pathPrefix, ordered by ARN.
func (s *MemoryStorage) ListAttachedGroupPolicies(_ context.Context, groupName, pathPrefix string, page PageRequest) ([]AttachedPolicy, PageInfo, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	group, err := s.groupLocked(groupName)
	if err != nil {
		return nil, PageInfo{}, err
	}

	return s.pageAttachedPoliciesLocked(group.AttachedPolicies, pathPrefix, attachedGroupPoliciesScope+groupKey(groupName), page)
}

// pageAttachedPoliciesLocked cuts one page out of the attached policies whose
// path starts with pathPrefix, ordered by ARN; the caller must hold s.mu.
func (s *MemoryStorage) pageAttachedPoliciesLocked(attached []AttachedPolicy, pathPrefix, scope string, page PageRequest) ([]AttachedPolicy, PageInfo, error) {
	if pathPrefix == "" {
		pathPrefix = defaultPath
	}

	matched := make([]AttachedPolicy, 0, len(attached))

	for _, ap := range attached {
		if strings.HasPrefix(policyPath(ap.PolicyArn), pathPrefix) {
			matched = append(matched, ap)
		}
	}

	sort.Slice(matched, func(i, j int) bool { return matched[i].PolicyArn < matched[j].PolicyArn })

	return paginate(matched, func(ap AttachedPolicy) string { return ap.PolicyArn }, scope, page, false)
}

// PutGroupPolicy creates or replaces an inline policy on a group.
func (s *MemoryStorage) PutGroupPolicy(_ context.Context, groupName, policyName, policyDocument string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	group, err := s.groupLocked(groupName)
	if err != nil {
		return err
	}

	if err := checkInlinePolicyQuota(inlinePolicyGroup, group.GroupName, maxGroupInlinePolicySize, group.InlinePolicies, policyName, policyDocument); err != nil {
		return err
	}

	if group.InlinePolicies == nil {
		group.InlinePolicies = make(map[string]string)
	}

	group.InlinePolicies[policyName] = policyDocument

	s.saveLocked()

	return nil
}

// GetGroupPolicy returns an inline policy of a group. The result carries the
// stored group name, which may differ in case from groupName.
func (s *MemoryStorage) GetGroupPolicy(_ context.Context, groupName, policyName string) (*GroupPolicy, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	group, err := s.groupLocked(groupName)
	if err != nil {
		return nil, err
	}

	doc, ok := group.InlinePolicies[policyName]
	if !ok {
		return nil, noSuchGroupPolicy(policyName)
	}

	return &GroupPolicy{GroupName: group.GroupName, PolicyName: policyName, PolicyDocument: doc}, nil
}

// DeleteGroupPolicy removes an inline policy from a group.
func (s *MemoryStorage) DeleteGroupPolicy(_ context.Context, groupName, policyName string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	group, err := s.groupLocked(groupName)
	if err != nil {
		return err
	}

	if _, ok := group.InlinePolicies[policyName]; !ok {
		return noSuchGroupPolicy(policyName)
	}

	delete(group.InlinePolicies, policyName)

	s.saveLocked()

	return nil
}

// ListGroupPolicies lists the names of the inline policies of a group.
func (s *MemoryStorage) ListGroupPolicies(_ context.Context, groupName string, page PageRequest) ([]string, PageInfo, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	group, err := s.groupLocked(groupName)
	if err != nil {
		return nil, PageInfo{}, err
	}

	names := slices.Sorted(maps.Keys(group.InlinePolicies))

	return paginate(names, func(name string) string { return name }, groupPoliciesScope+groupKey(groupName), page, false)
}

func noSuchGroupPolicy(name string) *Error {
	return &Error{Code: errNoSuchEntity, Message: fmt.Sprintf("The group policy with name %s cannot be found.", name)}
}

func policyNotAttachable(arn string) *Error {
	return &Error{Code: errNoSuchEntity, Message: fmt.Sprintf("Policy %s does not exist or is not attachable.", arn)}
}
