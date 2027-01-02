package iam

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"time"
)

const (
	userPoliciesScope         = "user-policies:"
	attachedUserPoliciesScope = "user-attached-policies:"

	accessKeyStatusInactive = "Inactive"
	accessKeyStatusExpired  = "Expired"

	// lastUsedUnknown is what IAM reports for the service and Region of a key
	// that has no recorded use.
	lastUsedUnknown = "N/A"
)

func noSuchUserPolicy(name string) *Error {
	return &Error{Code: errNoSuchEntity, Message: fmt.Sprintf("The user policy with name %s cannot be found.", name)}
}

func noSuchLoginProfile(userName string) *Error {
	return &Error{Code: errNoSuchEntity, Message: fmt.Sprintf("Login Profile for User %s cannot be found.", userName)}
}

func noSuchAccessKey(accessKeyID string) *Error {
	return &Error{Code: errNoSuchEntity, Message: fmt.Sprintf("The Access Key with id %s cannot be found.", accessKeyID)}
}

// UpdateUser changes the path and the name of a user. A rename carries the
// user's keys, group memberships and login profile along.
func (s *MemoryStorage) UpdateUser(_ context.Context, userName string, newPath, newUserName *string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	key, user, err := s.userLocked(userName)
	if err != nil {
		return err
	}

	name, path := key, user.Path

	if newUserName != nil {
		name = *newUserName
	}

	if newPath != nil {
		path = *newPath
	}

	// A user may be renamed to another spelling of its own name.
	if other, _, exists := findName(s.Users, name); exists && other != key {
		return &Error{
			Code:    errEntityAlreadyExists,
			Message: fmt.Sprintf("User with name %s already exists.", name),
		}
	}

	user.UserName = name
	user.Path = path
	user.Arn = fmt.Sprintf("arn:aws:iam::%s:user%s%s", s.accountID, path, name)

	if user.LoginProfile != nil {
		user.LoginProfile.UserName = name
	}

	if name != key {
		s.renameUserLocked(key, name)
	}

	s.saveLocked()

	return nil
}

// renameUserLocked re-keys everything that refers to a user by name; the
// caller must hold s.mu and have checked that to is free.
func (s *MemoryStorage) renameUserLocked(from, to string) {
	s.Users[to] = s.Users[from]
	delete(s.Users, from)

	keys := s.AccessKeys[from]
	delete(s.AccessKeys, from)

	for _, key := range keys {
		key.UserName = to
	}

	s.AccessKeys[to] = keys

	for _, device := range s.MFADevices {
		if device.UserName == from {
			device.UserName = to
		}
	}

	for _, group := range s.Groups {
		if i := slices.Index(group.Members, from); i >= 0 {
			group.Members[i] = to
		}
	}
}

// PutUserPolicy creates or replaces an inline policy on a user.
func (s *MemoryStorage) PutUserPolicy(_ context.Context, userName, policyName, policyDocument string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	_, user, err := s.userLocked(userName)
	if err != nil {
		return err
	}

	if err := checkInlinePolicyQuota(inlinePolicyUser, userName, maxUserInlinePolicySize, user.InlinePolicies, policyName, policyDocument); err != nil {
		return err
	}

	if user.InlinePolicies == nil {
		user.InlinePolicies = make(map[string]string)
	}

	user.InlinePolicies[policyName] = policyDocument

	s.saveLocked()

	return nil
}

// GetUserPolicy returns an inline policy of a user.
func (s *MemoryStorage) GetUserPolicy(_ context.Context, userName, policyName string) (*UserPolicy, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	key, user, err := s.userLocked(userName)
	if err != nil {
		return nil, err
	}

	doc, ok := user.InlinePolicies[policyName]
	if !ok {
		return nil, noSuchUserPolicy(policyName)
	}

	return &UserPolicy{UserName: key, PolicyName: policyName, PolicyDocument: doc}, nil
}

// DeleteUserPolicy removes an inline policy from a user.
func (s *MemoryStorage) DeleteUserPolicy(_ context.Context, userName, policyName string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	_, user, err := s.userLocked(userName)
	if err != nil {
		return err
	}

	if _, ok := user.InlinePolicies[policyName]; !ok {
		return noSuchUserPolicy(policyName)
	}

	delete(user.InlinePolicies, policyName)

	s.saveLocked()

	return nil
}

// ListUserPolicies lists the names of the inline policies of a user.
func (s *MemoryStorage) ListUserPolicies(_ context.Context, userName string, page PageRequest) ([]string, PageInfo, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	key, user, err := s.userLocked(userName)
	if err != nil {
		return nil, PageInfo{}, err
	}

	names := slices.Sorted(maps.Keys(user.InlinePolicies))

	return paginate(names, func(name string) string { return name }, userPoliciesScope+key, page, false)
}

// ListAttachedUserPolicies lists the managed policies attached to a user whose
// path starts with pathPrefix, ordered by ARN.
func (s *MemoryStorage) ListAttachedUserPolicies(_ context.Context, userName, pathPrefix string, page PageRequest) ([]AttachedPolicy, PageInfo, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	key, user, err := s.userLocked(userName)
	if err != nil {
		return nil, PageInfo{}, err
	}

	return s.pageAttachedPoliciesLocked(user.AttachedPolicies, pathPrefix, attachedUserPoliciesScope+key, page)
}

// CreateLoginProfile gives a user a console password. Only the profile
// settings are kept; the password itself is not stored.
func (s *MemoryStorage) CreateLoginProfile(_ context.Context, userName string, passwordResetRequired bool, maxSigninSessionDuration *int) (*LoginProfile, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	key, user, err := s.userLocked(userName)
	if err != nil {
		return nil, err
	}

	if user.LoginProfile != nil {
		return nil, &Error{
			Code:    errEntityAlreadyExists,
			Message: fmt.Sprintf("Login Profile for User %s already exists.", userName),
		}
	}

	user.LoginProfile = &LoginProfile{
		UserName:                 key,
		CreateDate:               time.Now().UTC(),
		PasswordResetRequired:    passwordResetRequired,
		MaxSigninSessionDuration: copyInt(maxSigninSessionDuration),
	}

	s.saveLocked()

	return copyLoginProfile(user.LoginProfile), nil
}

// GetLoginProfile returns the console password settings of a user.
func (s *MemoryStorage) GetLoginProfile(_ context.Context, userName string) (*LoginProfile, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	_, user, err := s.userLocked(userName)
	if err != nil {
		return nil, err
	}

	if user.LoginProfile == nil {
		return nil, noSuchLoginProfile(userName)
	}

	return copyLoginProfile(user.LoginProfile), nil
}

// UpdateLoginProfile changes the console password settings of a user.
func (s *MemoryStorage) UpdateLoginProfile(_ context.Context, userName string, update LoginProfileUpdate) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	_, user, err := s.userLocked(userName)
	if err != nil {
		return err
	}

	if user.LoginProfile == nil {
		return noSuchLoginProfile(userName)
	}

	if update.PasswordResetRequired != nil {
		user.LoginProfile.PasswordResetRequired = *update.PasswordResetRequired
	}

	switch {
	case update.ResetMaxSigninSessionDuration:
		user.LoginProfile.MaxSigninSessionDuration = nil
	case update.MaxSigninSessionDuration != nil:
		user.LoginProfile.MaxSigninSessionDuration = copyInt(update.MaxSigninSessionDuration)
	}

	s.saveLocked()

	return nil
}

// DeleteLoginProfile removes the console password of a user.
func (s *MemoryStorage) DeleteLoginProfile(_ context.Context, userName string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	_, user, err := s.userLocked(userName)
	if err != nil {
		return err
	}

	if user.LoginProfile == nil {
		return noSuchLoginProfile(userName)
	}

	user.LoginProfile = nil

	s.saveLocked()

	return nil
}

// UpdateAccessKey sets the status of an access key. An empty userName selects
// the user that owns the key, which is what IAM does for the calling user.
func (s *MemoryStorage) UpdateAccessKey(_ context.Context, userName, accessKeyID, status string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if userName == "" {
		owner, ok := s.accessKeyOwnerLocked(accessKeyID)
		if !ok {
			return noSuchAccessKey(accessKeyID)
		}

		userName = owner
	}

	owner, _, err := s.userLocked(userName)
	if err != nil {
		return err
	}

	key, ok := s.AccessKeys[owner][accessKeyID]
	if !ok {
		return noSuchAccessKey(accessKeyID)
	}

	key.Status = status

	s.saveLocked()

	return nil
}

// GetAccessKeyLastUsed returns the owner of an access key and when it was last used.
func (s *MemoryStorage) GetAccessKeyLastUsed(_ context.Context, accessKeyID string) (string, AccessKeyLastUsed, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	owner, ok := s.accessKeyOwnerLocked(accessKeyID)
	if !ok {
		return "", AccessKeyLastUsed{}, noSuchAccessKey(accessKeyID)
	}

	return owner, AccessKeyLastUsed{ServiceName: lastUsedUnknown, Region: lastUsedUnknown}, nil
}

// accessKeyOwnerLocked returns the user that owns accessKeyID; the caller must
// hold s.mu.
func (s *MemoryStorage) accessKeyOwnerLocked(accessKeyID string) (string, bool) {
	for owner, keys := range s.AccessKeys {
		if _, ok := keys[accessKeyID]; ok {
			return owner, true
		}
	}

	return "", false
}

func copyInt(p *int) *int {
	if p == nil {
		return nil
	}

	v := *p

	return &v
}

func copyLoginProfile(p *LoginProfile) *LoginProfile {
	out := *p
	out.MaxSigninSessionDuration = copyInt(p.MaxSigninSessionDuration)

	return &out
}
