package iam

import (
	"maps"
	"slices"
)

// The values storage hands out are copies: callers read them after the lock is
// released, while other requests change the stored ones.

// copyUser returns a User that shares no mutable state with u.
func copyUser(u *User) *User {
	out := *u
	out.Tags = slices.Clone(u.Tags)
	out.AttachedPolicies = slices.Clone(u.AttachedPolicies)
	out.InlinePolicies = maps.Clone(u.InlinePolicies)
	out.SSHPublicKeys = slices.Clone(u.SSHPublicKeys)
	out.SigningCertificates = slices.Clone(u.SigningCertificates)
	out.ServiceCredentials = slices.Clone(u.ServiceCredentials)

	if u.LoginProfile != nil {
		out.LoginProfile = copyLoginProfile(u.LoginProfile)
	}

	out.PermissionsBoundary = copyBoundary(u.PermissionsBoundary)

	return &out
}

func copyBoundary(b *PermissionsBoundary) *PermissionsBoundary {
	if b == nil {
		return nil
	}

	out := *b

	return &out
}

// copyRole returns a Role that shares no mutable state with r.
func copyRole(r *Role) *Role {
	out := *r
	out.Tags = slices.Clone(r.Tags)
	out.AttachedPolicies = slices.Clone(r.AttachedPolicies)
	out.InlinePolicies = maps.Clone(r.InlinePolicies)
	out.PermissionsBoundary = copyBoundary(r.PermissionsBoundary)

	return &out
}

// copyOIDCProvider returns an OIDCProvider that shares no mutable state with p.
func copyOIDCProvider(p *OIDCProvider) *OIDCProvider {
	out := *p
	out.ClientIDList = slices.Clone(p.ClientIDList)
	out.ThumbprintList = slices.Clone(p.ThumbprintList)
	out.Tags = slices.Clone(p.Tags)

	return &out
}

// profileViewLocked returns a copy of p holding its roles as they are now. A
// stored profile only says which role it holds, by name. The caller must hold
// s.mu.
func (s *MemoryStorage) profileViewLocked(p *InstanceProfile) *InstanceProfile {
	out := *p
	out.Tags = slices.Clone(p.Tags)
	out.Roles = nil

	for i := range p.Roles {
		if role, ok := s.Roles[p.Roles[i].RoleName]; ok {
			out.Roles = append(out.Roles, *copyRole(role))
		}
	}

	return &out
}
