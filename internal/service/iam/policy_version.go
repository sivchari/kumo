package iam

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	maxPolicyVersions   = 5
	defaultVersionID    = "v1"
	policyVersionsScope = "policy-versions:"
)

func policyNotFound(arn string) *Error {
	return &Error{Code: errNoSuchEntity, Message: fmt.Sprintf("Policy %s was not found.", arn)}
}

func policyVersionNotFound(arn, versionID string) *Error {
	return &Error{
		Code:    errNoSuchEntity,
		Message: fmt.Sprintf("Policy %s version %s does not exist or is not attachable.", arn, versionID),
	}
}

// versionNumber returns the numeric part of a version ID such as "v3".
func versionNumber(versionID string) int {
	digits, _, _ := strings.Cut(strings.TrimPrefix(versionID, "v"), ".")

	n, _ := strconv.Atoi(digits)

	return n
}

// copyPolicy returns a Policy that shares no mutable state with p.
func copyPolicy(p *Policy) *Policy {
	out := *p
	out.Tags = slices.Clone(p.Tags)
	out.Versions = slices.Clone(p.Versions)

	return &out
}

// migrateLegacyPolicy gives a policy loaded from a snapshot that predates
// versions the single version those snapshots held.
func migrateLegacyPolicy(p *Policy) {
	if len(p.Versions) == 0 {
		id := p.DefaultVersionID
		if id == "" {
			id = defaultVersionID
		}

		p.Versions = []PolicyVersion{{Document: p.PolicyDocument, VersionID: id, CreateDate: p.CreateDate}}
		p.LastVersion = versionNumber(id)
		p.DefaultVersionID = id
	}

	p.PolicyDocument = ""
}

// reportedVersion returns v as reported to callers, with the default flag
// derived from the policy.
func reportedVersion(p *Policy, v PolicyVersion, withDocument bool) PolicyVersion {
	v.IsDefaultVersion = v.VersionID == p.DefaultVersionID
	if !withDocument {
		v.Document = ""
	}

	return v
}

// versionIndex returns the position of versionID in p.Versions, or -1.
func versionIndex(p *Policy, versionID string) int {
	return slices.IndexFunc(p.Versions, func(v PolicyVersion) bool { return v.VersionID == versionID })
}

// CreatePolicyVersion adds a version to a managed policy, making it the
// default version when setAsDefault is set.
func (s *MemoryStorage) CreatePolicyVersion(_ context.Context, policyArn, document string, setAsDefault bool) (*PolicyVersion, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	policy, ok := s.Policies[policyArn]
	if !ok {
		return nil, policyNotAttachable(policyArn)
	}

	if len(policy.Versions) >= maxPolicyVersions {
		return nil, &Error{
			Code: errLimitExceeded,
			Message: fmt.Sprintf("A managed policy can have up to %d versions. "+
				"Before you create a new version, you must delete an existing version.", maxPolicyVersions),
		}
	}

	now := time.Now().UTC()

	policy.LastVersion++
	version := PolicyVersion{
		Document:   document,
		VersionID:  fmt.Sprintf("v%d", policy.LastVersion),
		CreateDate: now,
	}
	policy.Versions = append(policy.Versions, version)

	if setAsDefault {
		policy.DefaultVersionID = version.VersionID
	}

	// UpdateDate tracks the newest version, not only default changes.
	policy.UpdateDate = now

	s.saveLocked()

	out := reportedVersion(policy, version, false)

	return &out, nil
}

// GetPolicyVersion returns one version of a managed policy, document included.
func (s *MemoryStorage) GetPolicyVersion(_ context.Context, policyArn, versionID string) (*PolicyVersion, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	policy, ok := s.Policies[policyArn]
	if !ok {
		return nil, policyVersionNotFound(policyArn, versionID)
	}

	i := versionIndex(policy, versionID)
	if i < 0 {
		return nil, policyVersionNotFound(policyArn, versionID)
	}

	out := reportedVersion(policy, policy.Versions[i], true)

	return &out, nil
}

// DeletePolicyVersion removes a non-default version of a managed policy.
func (s *MemoryStorage) DeletePolicyVersion(_ context.Context, policyArn, versionID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	policy, ok := s.Policies[policyArn]
	if !ok {
		return policyNotFound(policyArn)
	}

	i := versionIndex(policy, versionID)
	if i < 0 {
		return policyVersionNotFound(policyArn, versionID)
	}

	if policy.DefaultVersionID == versionID {
		return &Error{Code: errDeleteConflict, Message: "Cannot delete the default version of a policy."}
	}

	policy.Versions = slices.Delete(policy.Versions, i, i+1)

	s.saveLocked()

	return nil
}

// ListPolicyVersions lists the versions of a managed policy, newest first and
// without their documents.
func (s *MemoryStorage) ListPolicyVersions(_ context.Context, policyArn string, page PageRequest) ([]PolicyVersion, PageInfo, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	policy, ok := s.Policies[policyArn]
	if !ok {
		return nil, PageInfo{}, policyNotAttachable(policyArn)
	}

	versions := make([]PolicyVersion, 0, len(policy.Versions))
	for _, v := range policy.Versions {
		versions = append(versions, reportedVersion(policy, v, false))
	}

	slices.SortFunc(versions, func(a, b PolicyVersion) int { return versionNumber(b.VersionID) - versionNumber(a.VersionID) })

	// Zero-padded so the string order of the keys is the numeric order.
	key := func(v PolicyVersion) string { return fmt.Sprintf("%010d", versionNumber(v.VersionID)) }

	return paginate(versions, key, policyVersionsScope+policyArn, page, true)
}

// SetDefaultPolicyVersion makes versionID the operative version of a managed policy.
func (s *MemoryStorage) SetDefaultPolicyVersion(_ context.Context, policyArn, versionID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	policy, ok := s.Policies[policyArn]
	if !ok {
		return policyNotFound(policyArn)
	}

	if versionIndex(policy, versionID) < 0 {
		return policyVersionNotFound(policyArn, versionID)
	}

	policy.DefaultVersionID = versionID

	s.saveLocked()

	return nil
}
