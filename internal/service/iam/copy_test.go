package iam

import (
	"context"
	"encoding/json"
	"sync"
	"testing"
)

const (
	held       = "held"
	heldPolicy = "arn:aws:iam::000000000000:policy/held"
)

// sharedEntities holds one entity of every kind, all named "held".
type sharedEntities struct {
	storage *MemoryStorage
	keyID   string
	oidcARN string
}

func must(t *testing.T, errs ...error) {
	t.Helper()

	for _, err := range errs {
		if err != nil {
			t.Error(err)
		}
	}
}

func newSharedEntities(t *testing.T) sharedEntities {
	t.Helper()

	ctx := t.Context()
	s := NewMemoryStorage()
	s.accountID = "000000000000"

	_, userErr := s.CreateUser(ctx, &CreateUserRequest{UserName: held})
	_, roleErr := s.CreateRole(ctx, &CreateRoleRequest{RoleName: held, AssumeRolePolicyDocument: testDocument})
	_, policyErr := s.CreatePolicy(ctx, &CreatePolicyRequest{PolicyName: held, PolicyDocument: testDocument})
	_, groupErr := s.CreateGroup(ctx, held, "")
	_, profileErr := s.CreateInstanceProfile(ctx, held, "")
	provider, oidcErr := s.CreateOIDCProvider(ctx, "https://example.com", []string{"a"}, []string{"b"})
	_, loginErr := s.CreateLoginProfile(ctx, held, false, nil)
	key, keyErr := s.CreateAccessKey(ctx, held)

	must(t, userErr, roleErr, policyErr, groupErr, profileErr, oidcErr, loginErr, keyErr,
		s.AddUserToGroup(ctx, held, held))

	return sharedEntities{storage: s, keyID: key.AccessKeyID, oidcARN: provider.Arn}
}

// change writes to every entity, leaving them as they were but for the access
// key, the role description and the thumbprints.
func (e sharedEntities) change(ctx context.Context, t *testing.T, value string) {
	t.Helper()

	s := e.storage
	tags := []Tag{{Key: value, Value: value}}
	path := "/" + value + "/"

	must(t,
		s.UpdateUser(ctx, held, &path, nil),
		s.TagUser(ctx, held, tags),
		s.UntagUser(ctx, held, []string{value}),
		s.PutUserPolicy(ctx, held, value, testDocument),
		s.DeleteUserPolicy(ctx, held, value),
		s.AttachUserPolicy(ctx, held, heldPolicy),
		s.DetachUserPolicy(ctx, held, heldPolicy),
		s.UpdateLoginProfile(ctx, held, LoginProfileUpdate{PasswordResetRequired: new(value == "w")}),
		s.UpdateAccessKey(ctx, held, e.keyID, accessKeyStatusInactive),
		s.UpdateRole(ctx, held, &value, nil),
		s.TagRole(ctx, held, tags),
		s.UntagRole(ctx, held, []string{value}),
		s.PutRolePolicy(ctx, held, value, testDocument),
		s.DeleteRolePolicy(ctx, held, value),
		s.AttachRolePolicy(ctx, held, heldPolicy),
		s.DetachRolePolicy(ctx, held, heldPolicy),
		s.AddRoleToInstanceProfile(ctx, held, held),
		s.RemoveRoleFromInstanceProfile(ctx, held, held),
		s.UpdateOIDCProviderThumbprint(ctx, e.oidcARN, []string{value}),
	)
}

// read returns everything storage hands out about the entities, as JSON.
func (e sharedEntities) read(ctx context.Context, t *testing.T) (values []any, encoded string) {
	t.Helper()

	s := e.storage
	user, userErr := s.GetUser(ctx, held)
	users, usersErr := s.ListUsers(ctx, "", 0)
	membership, groupErr := s.GetGroup(ctx, held, PageRequest{})
	role, roleErr := s.GetRole(ctx, held)
	roles, rolesErr := s.ListRoles(ctx, "", 0)
	policies, policiesErr := s.ListPolicies(ctx, "", 0, false)
	profile, profileErr := s.GetInstanceProfile(ctx, held)
	profiles, profilesErr := s.ListInstanceProfiles(ctx, "", 0)
	ofRole, ofRoleErr := s.ListInstanceProfilesForRoleReal(ctx, held)
	provider, providerErr := s.GetOIDCProvider(ctx, e.oidcARN)

	must(t, userErr, usersErr, groupErr, roleErr, rolesErr, policiesErr, profileErr, profilesErr, ofRoleErr, providerErr)

	values = []any{user, users, membership, role, roles, policies, profile, profiles, ofRole, provider}

	data, err := json.Marshal(values)
	must(t, err)

	return values, string(data)
}

// TestMemoryStorage_ReturnsCopies holds what storage returned while the stored
// entities change: the held values must not.
func TestMemoryStorage_ReturnsCopies(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	e := newSharedEntities(t)

	created, err := e.storage.CreateRole(ctx, &CreateRoleRequest{RoleName: "created", AssumeRolePolicyDocument: testDocument})
	must(t, err, e.storage.UpdateRole(ctx, "created", new("later"), nil))

	if created.Description != "" {
		t.Errorf("the created role changed: %+v", created)
	}

	values, before := e.read(ctx, t)
	e.change(ctx, t, "w")

	after, err := json.Marshal(values)
	must(t, err)

	if string(after) != before {
		t.Errorf("held values changed:\n before %s\n after  %s", before, after)
	}
}

// TestMemoryStorage_ReadsDuringWrites reads every entity while it is written.
// The race detector fails it when storage hands out what it keeps.
func TestMemoryStorage_ReadsDuringWrites(t *testing.T) {
	t.Parallel()

	const rounds = 100

	ctx := t.Context()
	e := newSharedEntities(t)

	var wg sync.WaitGroup

	wg.Go(func() {
		for range rounds {
			e.change(ctx, t, "w")
		}
	})

	for range rounds {
		e.read(ctx, t)
	}

	wg.Wait()
}
