package acmpca

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"time"

	"github.com/sivchari/kumo/internal/service"
)

// acmPrincipal is the only principal AWS Private CA permissions can name.
const acmPrincipal = "acm.amazonaws.com"

// Limits of permissions and resource policies.
const (
	maxPermissionActions = 4
	maxPolicyLength      = 81920
)

// permissionActions are the actions a permission can grant.
var permissionActions = []string{
	"IssueCertificate", "GetCertificate", "ListPermissions", "CreateCertificateAuthorityAssociation",
	"DescribeCertificateAuthority", "GetCertificateAuthorityCertificate", "DeleteCertificateAuthorityAssociation",
}

// accountIDPattern is the shape of an AWS account ID.
var accountIDPattern = regexp.MustCompile(`^\d{12}$`)

// sourceAccountOf returns the account a permission is for: the calling
// account unless the request names one.
func sourceAccountOf(requested string) (string, error) {
	if requested == "" {
		return service.AccountID(), nil
	}

	if !accountIDPattern.MatchString(requested) {
		return "", newError(errInvalidRequest, "SourceAccount must be a 12-digit account ID")
	}

	return requested, nil
}

// checkPermissionRequest validates the principal and actions of a permission.
func checkPermissionRequest(principal string, actions []string) error {
	if principal != acmPrincipal {
		return newError(errInvalidRequest, "The only valid Principal is %s", acmPrincipal)
	}

	if len(actions) == 0 || len(actions) > maxPermissionActions {
		return newError(errInvalidRequest, "Actions must list between 1 and %d actions", maxPermissionActions)
	}

	for _, action := range actions {
		if !slices.Contains(permissionActions, action) {
			return newError(errInvalidRequest, "Action %q is not valid; valid actions are %v", action, permissionActions)
		}
	}

	return nil
}

// CreatePermission grants the ACM service principal permissions on a CA.
func (s *MemoryStorage) CreatePermission(_ context.Context, in *CreatePermissionInput) (*Empty, error) {
	if err := checkPermissionRequest(in.Principal, in.Actions); err != nil {
		return nil, err
	}

	sourceAccount, err := sourceAccountOf(in.SourceAccount)
	if err != nil {
		return nil, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	a, err := s.usableLocked(in.CertificateAuthorityArn)
	if err != nil {
		return nil, err
	}

	if indexOfPermission(a, in.Principal, sourceAccount) >= 0 {
		return nil, newError(errPermissionExists, "The permission for %s already exists on %s", in.Principal, a.CA.Arn)
	}

	actions := slices.Clone(in.Actions)
	slices.Sort(actions)

	a.Permissions = append(a.Permissions, Permission{
		Actions:                 slices.Compact(actions),
		CertificateAuthorityArn: a.CA.Arn,
		CreatedAt:               timestampOf(s.now().UTC().Truncate(time.Second)),
		Principal:               in.Principal,
		SourceAccount:           sourceAccount,
	})

	s.saveLocked()

	return &Empty{}, nil
}

// indexOfPermission returns the index of the permission for a principal and
// source account, or -1.
func indexOfPermission(a *authority, principal, sourceAccount string) int {
	return slices.IndexFunc(a.Permissions, func(p Permission) bool {
		return p.Principal == principal && p.SourceAccount == sourceAccount
	})
}

// DeletePermission revokes the permissions of a principal on a CA.
func (s *MemoryStorage) DeletePermission(_ context.Context, in *DeletePermissionInput) (*Empty, error) {
	sourceAccount, err := sourceAccountOf(in.SourceAccount)
	if err != nil {
		return nil, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	a, err := s.usableLocked(in.CertificateAuthorityArn)
	if err != nil {
		return nil, err
	}

	i := indexOfPermission(a, in.Principal, sourceAccount)
	if i < 0 {
		return nil, newError(errResourceNotFound, "No permission for %s exists on %s", in.Principal, a.CA.Arn)
	}

	a.Permissions = slices.Delete(a.Permissions, i, i+1)

	s.saveLocked()

	return &Empty{}, nil
}

// ListPermissions lists the permissions on a CA.
func (s *MemoryStorage) ListPermissions(_ context.Context, in *ListPermissionsInput) (*ListPermissionsOutput, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	a, err := s.usableLocked(in.CertificateAuthorityArn)
	if err != nil {
		return nil, err
	}

	page, next, err := paginate(slices.Clone(a.Permissions), in.MaxResults, in.NextToken, maxListItems)
	if err != nil {
		return nil, err
	}

	return &ListPermissionsOutput{Permissions: page, NextToken: next}, nil
}

// policyStatement is the part of an IAM policy statement kumo validates.
type policyStatement struct {
	Effect    string
	Principal json.RawMessage
	Action    json.RawMessage
	Resource  json.RawMessage
}

// policyDocument is the part of an IAM policy kumo validates.
type policyDocument struct {
	Statement json.RawMessage
}

// validatePolicy checks that policy is an IAM policy whose statements name
// the CA as their resource.
func validatePolicy(policy, caARN string) error {
	invalid := newError(errInvalidPolicy, "The resource policy is invalid or is missing a required statement")

	if policy == "" || len(policy) > maxPolicyLength {
		return invalid
	}

	var doc policyDocument
	if err := json.Unmarshal([]byte(policy), &doc); err != nil || len(doc.Statement) == 0 {
		return invalid
	}

	statements, err := decodeStatements(doc.Statement)
	if err != nil || len(statements) == 0 {
		return invalid
	}

	for _, st := range statements {
		if (st.Effect != "Allow" && st.Effect != "Deny") || len(st.Principal) == 0 || len(st.Action) == 0 || !namesResource(st.Resource, caARN) {
			return invalid
		}
	}

	return nil
}

// decodeStatements decodes the Statement member, a statement or a list of them.
func decodeStatements(raw json.RawMessage) ([]policyStatement, error) {
	var list []policyStatement
	if err := json.Unmarshal(raw, &list); err == nil {
		return list, nil
	}

	var single policyStatement
	if err := json.Unmarshal(raw, &single); err != nil {
		return nil, fmt.Errorf("invalid policy statement: %w", err)
	}

	return []policyStatement{single}, nil
}

// namesResource reports whether a statement Resource member is, or includes, arn.
func namesResource(raw json.RawMessage, arn string) bool {
	var one string
	if err := json.Unmarshal(raw, &one); err == nil {
		return one == arn
	}

	var many []string
	if err := json.Unmarshal(raw, &many); err != nil {
		return false
	}

	return slices.Contains(many, arn)
}

// PutPolicy attaches a resource policy to a CA.
func (s *MemoryStorage) PutPolicy(_ context.Context, in *PutPolicyInput) (*Empty, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	a, err := s.usableLocked(in.ResourceArn)
	if err != nil {
		return nil, err
	}

	if err := validatePolicy(in.Policy, a.CA.Arn); err != nil {
		return nil, err
	}

	policy := in.Policy
	a.Policy = &policy

	s.saveLocked()

	return &Empty{}, nil
}

// GetPolicy returns the resource policy of a CA.
func (s *MemoryStorage) GetPolicy(_ context.Context, in *GetPolicyInput) (*GetPolicyOutput, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	a, err := s.usableLocked(in.ResourceArn)
	if err != nil {
		return nil, err
	}

	if a.Policy == nil {
		return nil, newError(errResourceNotFound, "The certificate authority %s has no resource policy", a.CA.Arn)
	}

	return &GetPolicyOutput{Policy: *a.Policy}, nil
}

// DeletePolicy removes the resource policy of a CA.
func (s *MemoryStorage) DeletePolicy(_ context.Context, in *DeletePolicyInput) (*Empty, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	a, err := s.usableLocked(in.ResourceArn)
	if err != nil {
		return nil, err
	}

	if a.Policy == nil {
		return nil, newError(errResourceNotFound, "The certificate authority %s has no resource policy", a.CA.Arn)
	}

	a.Policy = nil

	s.saveLocked()

	return &Empty{}, nil
}

// TagCertificateAuthority adds tags to a CA, replacing the value of a key it already has.
func (s *MemoryStorage) TagCertificateAuthority(_ context.Context, in *TagCertificateAuthorityInput) (*Empty, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	a, err := s.usableLocked(in.CertificateAuthorityArn)
	if err != nil {
		return nil, err
	}

	tags, err := mergeTags(a.Tags, in.Tags)
	if err != nil {
		return nil, err
	}

	a.Tags = tags

	s.saveLocked()

	return &Empty{}, nil
}

// UntagCertificateAuthority removes tags from a CA. A tag with a value is
// removed only if the CA's tag has that value; a tag without one is removed
// whatever its value.
func (s *MemoryStorage) UntagCertificateAuthority(_ context.Context, in *UntagCertificateAuthorityInput) (*Empty, error) {
	for _, t := range in.Tags {
		if t.Key == "" {
			return nil, newError(errInvalidTag, "A tag key is required")
		}
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	a, err := s.usableLocked(in.CertificateAuthorityArn)
	if err != nil {
		return nil, err
	}

	a.Tags = slices.DeleteFunc(a.Tags, func(have Tag) bool {
		return slices.ContainsFunc(in.Tags, func(remove Tag) bool {
			return remove.Key == have.Key && (remove.Value == nil || (have.Value != nil && *remove.Value == *have.Value))
		})
	})

	s.saveLocked()

	return &Empty{}, nil
}

// ListTags lists the tags of a CA.
func (s *MemoryStorage) ListTags(_ context.Context, in *ListTagsInput) (*ListTagsOutput, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	a, err := s.usableLocked(in.CertificateAuthorityArn)
	if err != nil {
		return nil, err
	}

	page, next, err := paginate(slices.Clone(a.Tags), in.MaxResults, in.NextToken, maxListItems)
	if err != nil {
		return nil, err
	}

	return &ListTagsOutput{Tags: page, NextToken: next}, nil
}
