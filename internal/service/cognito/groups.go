package cognito

import (
	"cmp"
	"context"
	"maps"
	"math"
	"net/http"
	"regexp"
	"slices"
	"time"
)

const (
	errGroupExists   = "GroupExistsException"
	errGroupNotFound = "ResourceNotFoundException"

	msgGroupNotFound = "Group not found."
)

// groupNamePattern is the form that Cognito takes a group name in, which has no
// spaces.
var groupNamePattern = regexp.MustCompile(`^[\p{L}\p{M}\p{S}\p{N}\p{P}]{1,128}$`)

// CreateGroup handles the CreateGroup API.
func (s *Service) CreateGroup(w http.ResponseWriter, r *http.Request) {
	var req GroupRequest
	if !decodeCognitoRequest(w, r, &req) {
		return
	}

	group, err := s.storage.CreateGroup(r.Context(), &req)
	writeGroup(w, group, err)
}

// GetGroup handles the GetGroup API.
func (s *Service) GetGroup(w http.ResponseWriter, r *http.Request) {
	var req GroupRequest
	if !decodeCognitoRequest(w, r, &req) {
		return
	}

	group, err := s.storage.GetGroup(r.Context(), req.UserPoolID, req.GroupName)
	writeGroup(w, group, err)
}

// UpdateGroup handles the UpdateGroup API.
func (s *Service) UpdateGroup(w http.ResponseWriter, r *http.Request) {
	var req GroupRequest
	if !decodeCognitoRequest(w, r, &req) {
		return
	}

	group, err := s.storage.UpdateGroup(r.Context(), &req)
	writeGroup(w, group, err)
}

// DeleteGroup handles the DeleteGroup API.
func (s *Service) DeleteGroup(w http.ResponseWriter, r *http.Request) {
	var req GroupRequest
	if !decodeCognitoRequest(w, r, &req) {
		return
	}

	writeEmpty(w, s.storage.DeleteGroup(r.Context(), req.UserPoolID, req.GroupName))
}

// ListGroups handles the ListGroups API.
func (s *Service) ListGroups(w http.ResponseWriter, r *http.Request) {
	var req ListGroupsRequest
	if !decodeCognitoRequest(w, r, &req) {
		return
	}

	limit, ok := pageSize(w, "Limit", req.Limit, 0)
	if !ok {
		return
	}

	groups, next, err := s.storage.ListGroups(r.Context(), req.UserPoolID, limit, req.NextToken)
	writeGroups(w, groups, next, err)
}

// AdminAddUserToGroup handles the AdminAddUserToGroup API.
func (s *Service) AdminAddUserToGroup(w http.ResponseWriter, r *http.Request) {
	var req GroupMembershipRequest
	if !decodeCognitoRequest(w, r, &req) {
		return
	}

	writeEmpty(w, s.storage.SetGroupMembership(r.Context(), &req, true))
}

// AdminRemoveUserFromGroup handles the AdminRemoveUserFromGroup API.
func (s *Service) AdminRemoveUserFromGroup(w http.ResponseWriter, r *http.Request) {
	var req GroupMembershipRequest
	if !decodeCognitoRequest(w, r, &req) {
		return
	}

	writeEmpty(w, s.storage.SetGroupMembership(r.Context(), &req, false))
}

// AdminListGroupsForUser handles the AdminListGroupsForUser API.
func (s *Service) AdminListGroupsForUser(w http.ResponseWriter, r *http.Request) {
	var req AdminListGroupsForUserRequest
	if !decodeCognitoRequest(w, r, &req) {
		return
	}

	limit, ok := pageSize(w, "Limit", req.Limit, 0)
	if !ok {
		return
	}

	groups, next, err := s.storage.ListGroupsForUser(r.Context(), req.UserPoolID, req.Username, limit, req.NextToken)
	writeGroups(w, groups, next, err)
}

// ListUsersInGroup handles the ListUsersInGroup API.
func (s *Service) ListUsersInGroup(w http.ResponseWriter, r *http.Request) {
	var req ListUsersInGroupRequest
	if !decodeCognitoRequest(w, r, &req) {
		return
	}

	limit, ok := pageSize(w, "Limit", req.Limit, 0)
	if !ok {
		return
	}

	users, next, err := s.storage.ListUsersInGroup(r.Context(), req.UserPoolID, req.GroupName, limit, req.NextToken)
	if err != nil {
		handleError(w, err)

		return
	}

	resp := &ListUsersInGroupResponse{Users: make([]*UserOutput, 0, len(users)), NextToken: next}
	for _, user := range users {
		resp.Users = append(resp.Users, userToOutput(user))
	}

	writeResponse(w, resp)
}

// groupClaims returns the claims that the groups of a user give their ID token
// and access token: the names of the groups and, in the ID token, their roles.
// The preferred role is that of the group with the highest precedence that has
// one, and is left out when groups of that precedence have different roles.
func groupClaims(groups []*Group) (id, access map[string]any) {
	id, access = map[string]any{}, map[string]any{}
	if len(groups) == 0 {
		return id, access
	}

	ordered := slices.Clone(groups)
	slices.SortStableFunc(ordered, func(a, b *Group) int { return cmp.Compare(a.rank(), b.rank()) })

	var names, roles, preferred []string

	var best int64

	for _, group := range ordered {
		names = append(names, group.GroupName)

		if group.RoleArn == "" {
			continue
		}

		if len(roles) == 0 {
			best = group.rank()
		}

		if !slices.Contains(roles, group.RoleArn) {
			roles = append(roles, group.RoleArn)
		}

		if group.rank() == best && !slices.Contains(preferred, group.RoleArn) {
			preferred = append(preferred, group.RoleArn)
		}
	}

	id["cognito:groups"], access["cognito:groups"] = names, names

	if len(roles) > 0 {
		id["cognito:roles"] = roles
	}

	if len(preferred) == 1 {
		id["cognito:preferred_role"] = preferred[0]
	}

	return id, access
}

// rank is the precedence of a group, of which one without comes last.
func (g *Group) rank() int64 {
	if g.Precedence == nil {
		return math.MaxInt64
	}

	return int64(*g.Precedence)
}

// writeGroup writes the response about one group, or err.
func writeGroup(w http.ResponseWriter, group *Group, err error) {
	if err != nil {
		handleError(w, err)

		return
	}

	writeResponse(w, &GroupResponse{Group: groupOutput(group)})
}

// writeGroups writes a page of groups, or err.
func writeGroups(w http.ResponseWriter, groups []*Group, next string, err error) {
	if err != nil {
		handleError(w, err)

		return
	}

	resp := &ListGroupsResponse{Groups: make([]*GroupOutput, 0, len(groups)), NextToken: next}
	for _, group := range groups {
		resp.Groups = append(resp.Groups, groupOutput(group))
	}

	writeResponse(w, resp)
}

// groupOutput converts a group for an API response.
func groupOutput(group *Group) *GroupOutput {
	return &GroupOutput{
		GroupName:        group.GroupName,
		UserPoolID:       group.UserPoolID,
		Description:      group.Description,
		RoleArn:          group.RoleArn,
		Precedence:       group.Precedence,
		CreationDate:     float64(group.CreationDate.Unix()),
		LastModifiedDate: float64(group.LastModifiedDate.Unix()),
	}
}

// change gives the group what the request gives, and refuses a precedence below
// the highest, which is 0.
func (g *Group) change(req *GroupRequest) error {
	if req.Precedence != nil && *req.Precedence < 0 {
		return invalidParameter("Precedence must be 0 or more")
	}

	if req.Description != nil {
		g.Description = *req.Description
	}

	if req.RoleArn != nil {
		g.RoleArn = *req.RoleArn
	}

	g.Precedence = cmp.Or(req.Precedence, g.Precedence)

	return nil
}

// CreateGroup creates a group without members.
func (s *MemoryStorage) CreateGroup(_ context.Context, req *GroupRequest) (*Group, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, ok := s.UserPools[req.UserPoolID]; !ok {
		return nil, &ServiceError{Code: errUserPoolNotFound, Message: msgUserPoolNotFound}
	}

	if !groupNamePattern.MatchString(req.GroupName) {
		return nil, invalidParameter("GroupName is required, without spaces, of at most 128 characters")
	}

	if s.Groups[req.UserPoolID][req.GroupName] != nil {
		return nil, &ServiceError{Code: errGroupExists, Message: "A group with the name already exists."}
	}

	now := time.Now()

	group := &Group{GroupName: req.GroupName, UserPoolID: req.UserPoolID, CreationDate: now, LastModifiedDate: now}
	if err := group.change(req); err != nil {
		return nil, err
	}

	if s.Groups[req.UserPoolID] == nil {
		s.Groups[req.UserPoolID] = map[string]*Group{}
	}

	s.Groups[req.UserPoolID][req.GroupName] = group

	s.saveLocked()

	return group, nil
}

// groupLocked returns a group of a pool. The caller must hold s.mu.
func (s *MemoryStorage) groupLocked(userPoolID, name string) (*Group, error) {
	if _, ok := s.UserPools[userPoolID]; !ok {
		return nil, &ServiceError{Code: errUserPoolNotFound, Message: msgUserPoolNotFound}
	}

	group, ok := s.Groups[userPoolID][name]
	if !ok {
		return nil, &ServiceError{Code: errGroupNotFound, Message: msgGroupNotFound}
	}

	return group, nil
}

// GetGroup returns a group.
func (s *MemoryStorage) GetGroup(_ context.Context, userPoolID, name string) (*Group, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	return s.groupLocked(userPoolID, name)
}

// UpdateGroup changes what a request gives of a group, and keeps the rest.
func (s *MemoryStorage) UpdateGroup(_ context.Context, req *GroupRequest) (*Group, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	group, err := s.groupLocked(req.UserPoolID, req.GroupName)
	if err != nil {
		return nil, err
	}

	updated := *group
	updated.LastModifiedDate = time.Now()

	if err := updated.change(req); err != nil {
		return nil, err
	}

	s.Groups[req.UserPoolID][req.GroupName] = &updated

	s.saveLocked()

	return &updated, nil
}

// DeleteGroup deletes a group, which its members leave.
func (s *MemoryStorage) DeleteGroup(_ context.Context, userPoolID, name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, err := s.groupLocked(userPoolID, name); err != nil {
		return err
	}

	delete(s.Groups[userPoolID], name)

	for _, user := range s.Users[userPoolID] {
		if slices.Contains(user.Groups, name) {
			s.setMemberLocked(user, name, false)
		}
	}

	s.saveLocked()

	return nil
}

// ListGroups lists the groups of a pool, ordered by name.
func (s *MemoryStorage) ListGroups(_ context.Context, userPoolID string, limit int32, nextToken string) ([]*Group, string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if _, ok := s.UserPools[userPoolID]; !ok {
		return nil, "", &ServiceError{Code: errUserPoolNotFound, Message: msgUserPoolNotFound}
	}

	groups := slices.Collect(maps.Values(s.Groups[userPoolID]))

	return pageByKey(groups, func(g *Group) string { return g.GroupName }, limit, nextToken, "ListGroups", userPoolID)
}

// SetGroupMembership adds a user to a group, or removes them from it.
func (s *MemoryStorage) SetGroupMembership(_ context.Context, req *GroupMembershipRequest, member bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, err := s.groupLocked(req.UserPoolID, req.GroupName); err != nil {
		return err
	}

	user := s.userLocked(req.UserPoolID, req.Username)
	if user == nil {
		return &ServiceError{Code: errUserNotFound, Message: msgUserNotFound}
	}

	s.setMemberLocked(user, req.GroupName, member)
	s.saveLocked()

	return nil
}

// setMemberLocked puts a group into the groups of a user, which stay ordered,
// or takes it out. The caller must hold s.mu and save.
func (s *MemoryStorage) setMemberLocked(user *User, group string, member bool) {
	groups := slices.DeleteFunc(slices.Clone(user.Groups), func(name string) bool { return name == group })
	if member {
		groups = append(groups, group)
		slices.Sort(groups)
	}

	s.editUserLocked(user).Groups = groups
}

// ListGroupsForUser lists the groups of a user, ordered by name.
func (s *MemoryStorage) ListGroupsForUser(
	_ context.Context, userPoolID, username string, limit int32, nextToken string,
) ([]*Group, string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	user := s.userLocked(userPoolID, username)
	if user == nil {
		return nil, "", &ServiceError{Code: errUserNotFound, Message: msgUserNotFound}
	}

	return pageByKey(s.userGroupsLocked(user), func(g *Group) string { return g.GroupName },
		limit, nextToken, "AdminListGroupsForUser", userPoolID, user.Username)
}

// userGroupsLocked returns the groups of a user. The caller must hold s.mu.
func (s *MemoryStorage) userGroupsLocked(user *User) []*Group {
	groups := make([]*Group, 0, len(user.Groups))

	for _, name := range user.Groups {
		if group, ok := s.Groups[user.UserPoolID][name]; ok {
			groups = append(groups, group)
		}
	}

	return groups
}

// ListUsersInGroup lists the members of a group, ordered by username.
func (s *MemoryStorage) ListUsersInGroup(
	_ context.Context, userPoolID, name string, limit int32, nextToken string,
) ([]*User, string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if _, err := s.groupLocked(userPoolID, name); err != nil {
		return nil, "", err
	}

	var members []*User

	for _, user := range s.Users[userPoolID] {
		if slices.Contains(user.Groups, name) {
			members = append(members, user)
		}
	}

	return pageByKey(members, func(u *User) string { return u.Username }, limit, nextToken,
		"ListUsersInGroup", userPoolID, name)
}
