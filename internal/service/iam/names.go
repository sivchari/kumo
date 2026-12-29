package iam

import (
	"fmt"
	"strings"
)

// findName returns the key of m that name refers to, and its value. IAM does
// not distinguish the names of its entities by case, but snapshots written
// before kumo did so may hold keys that differ only in case: the exact spelling
// selects its own entity, and any other one the first of them in byte order.
func findName[V any](m map[string]V, name string) (string, V, bool) {
	if v, ok := m[name]; ok {
		return name, v, true
	}

	var (
		key   string
		found bool
	)

	for k := range m {
		if strings.EqualFold(k, name) && (!found || k < key) {
			key, found = k, true
		}
	}

	return key, m[key], found
}

// userLocked looks a user up by name and returns the stored spelling, which
// access keys and group memberships refer to; the caller must hold s.mu.
func (s *MemoryStorage) userLocked(name string) (string, *User, error) {
	key, user, ok := findName(s.Users, name)
	if !ok {
		return "", nil, noSuchUser(name)
	}

	return key, user, nil
}

// roleLocked is userLocked for a role.
func (s *MemoryStorage) roleLocked(name string) (string, *Role, error) {
	key, role, ok := findName(s.Roles, name)
	if !ok {
		return "", nil, noSuchRole(name)
	}

	return key, role, nil
}

// profileLocked is userLocked for an instance profile.
func (s *MemoryStorage) profileLocked(name string) (string, *InstanceProfile, error) {
	key, profile, ok := findName(s.InstanceProfiles, name)
	if !ok {
		return "", nil, &Error{Code: errNoSuchEntity, Message: fmt.Sprintf("Instance profile %s does not exist.", name)}
	}

	return key, profile, nil
}

// policyPath returns the path of a managed policy, which its ARN holds between
// "policy" and the name.
func policyPath(arn string) string {
	_, resource, _ := strings.Cut(arn, ":policy")

	return resource[:strings.LastIndex(resource, "/")+1]
}

// policyNamedLocked reports whether a managed policy of any path has the name;
// the caller must hold s.mu.
func (s *MemoryStorage) policyNamedLocked(name string) bool {
	for _, policy := range s.Policies {
		if strings.EqualFold(policy.PolicyName, name) {
			return true
		}
	}

	return false
}
