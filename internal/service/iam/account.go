package iam

import (
	"context"
	"fmt"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strings"
)

const (
	minAccountAliasLength = 3
	maxAccountAliasLength = 63
)

// An alias is lowercase letters, digits and single dashes, and neither starts
// nor ends with a dash.
var accountAliasPattern = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

// The account quotas kumo reports. Those named after a kumo limit are the ones
// it enforces; the others are the AWS defaults.
const (
	quotaUsers               = 5000
	quotaGroups              = 300
	quotaRoles               = 1000
	quotaPolicies            = 1500
	quotaInstanceProfiles    = 1000
	quotaServerCertificates  = 20
	quotaAccessKeysPerUser   = 2
	quotaPolicyVersionsInUse = 10000
)

// CreateAccountAliasResponse represents a CreateAccountAlias response.
type CreateAccountAliasResponse struct {
	ResponseMetadata ResponseMetadata `xml:"ResponseMetadata"`
}

// DeleteAccountAliasResponse represents a DeleteAccountAlias response.
type DeleteAccountAliasResponse struct {
	ResponseMetadata ResponseMetadata `xml:"ResponseMetadata"`
}

// ListAccountAliasesResult holds the alias of the account, if it has one.
type ListAccountAliasesResult struct {
	AccountAliases Members[string] `xml:"AccountAliases"`
	IsTruncated    bool            `xml:"IsTruncated"`
}

// ListAccountAliasesResponse represents a ListAccountAliases response.
type ListAccountAliasesResponse struct {
	ListAccountAliasesResult ListAccountAliasesResult `xml:"ListAccountAliasesResult"`
	ResponseMetadata         ResponseMetadata         `xml:"ResponseMetadata"`
}

// SummaryEntry is one number of the account summary.
type SummaryEntry struct {
	Key   string `xml:"key"`
	Value int    `xml:"value"`
}

// SummaryMap is the account summary in the map form of the Query protocol.
type SummaryMap struct {
	Entries []SummaryEntry `xml:"entry"`
}

// GetAccountSummaryResult holds the account summary.
type GetAccountSummaryResult struct {
	SummaryMap SummaryMap `xml:"SummaryMap"`
}

// GetAccountSummaryResponse represents a GetAccountSummary response.
type GetAccountSummaryResponse struct {
	GetAccountSummaryResult GetAccountSummaryResult `xml:"GetAccountSummaryResult"`
	ResponseMetadata        ResponseMetadata        `xml:"ResponseMetadata"`
}

// CreateAccountAlias sets the alias of the account, replacing the one it had.
func (s *MemoryStorage) CreateAccountAlias(_ context.Context, alias string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.AccountAlias == alias {
		return &Error{Code: errEntityAlreadyExists, Message: fmt.Sprintf("The account alias %s already exists.", alias)}
	}

	s.AccountAlias = alias

	s.saveLocked()

	return nil
}

// DeleteAccountAlias removes the alias of the account.
func (s *MemoryStorage) DeleteAccountAlias(_ context.Context, alias string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.AccountAlias != alias {
		return &Error{Code: errNoSuchEntity, Message: fmt.Sprintf("The account alias %s cannot be found.", alias)}
	}

	s.AccountAlias = ""

	s.saveLocked()

	return nil
}

// ListAccountAliases returns the alias of the account, none or one.
func (s *MemoryStorage) ListAccountAliases(_ context.Context) ([]string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if s.AccountAlias == "" {
		return nil, nil
	}

	return []string{s.AccountAlias}, nil
}

// AccountSummary counts what the account holds, next to its quotas.
func (s *MemoryStorage) AccountSummary(_ context.Context) (map[string]int, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	versions := 0
	for _, policy := range s.Policies {
		versions += len(policy.Versions)
	}

	assigned := 0

	for _, device := range s.MFADevices {
		if device.UserName != "" {
			assigned++
		}
	}

	return map[string]int{
		"Users":               len(s.Users),
		"Groups":              len(s.Groups),
		"Roles":               len(s.Roles),
		"Policies":            len(s.Policies),
		"PolicyVersionsInUse": versions,
		"InstanceProfiles":    len(s.InstanceProfiles),
		"Providers":           len(s.OIDCProviders) + len(s.SAMLProviders),
		"ServerCertificates":  0,
		"MFADevices":          len(s.MFADevices),
		"MFADevicesInUse":     assigned,

		// There is no root user to have credentials of its own.
		"AccountMFAEnabled":                 0,
		"AccountAccessKeysPresent":          0,
		"AccountPasswordPresent":            0,
		"AccountSigningCertificatesPresent": 0,

		"UsersQuota":                      quotaUsers,
		"GroupsQuota":                     quotaGroups,
		"RolesQuota":                      quotaRoles,
		"PoliciesQuota":                   quotaPolicies,
		"InstanceProfilesQuota":           quotaInstanceProfiles,
		"ServerCertificatesQuota":         quotaServerCertificates,
		"PolicyVersionsInUseQuota":        quotaPolicyVersionsInUse,
		"AccessKeysPerUserQuota":          quotaAccessKeysPerUser,
		"GroupsPerUserQuota":              maxGroupsPerUser,
		"SigningCertificatesPerUserQuota": maxSigningCertificatesPerUser,
		"AttachedPoliciesPerUserQuota":    maxManagedPoliciesPerUser,
		"AttachedPoliciesPerGroupQuota":   maxManagedPoliciesPerGroup,
		"AttachedPoliciesPerRoleQuota":    maxManagedPoliciesPerRole,
		"VersionsPerPolicyQuota":          maxPolicyVersions,
		"UserPolicySizeQuota":             maxUserInlinePolicySize,
		"GroupPolicySizeQuota":            maxGroupInlinePolicySize,
		"RolePolicySizeQuota":             maxRoleInlinePolicySize,
		"PolicySizeQuota":                 maxManagedPolicySize,
		"AssumeRolePolicySizeQuota":       maxTrustPolicySize,
		"GlobalEndpointTokenVersion":      1,
	}, nil
}

// validateAccountAlias checks a required account alias.
func validateAccountAlias(alias string) *Error {
	switch {
	case alias == "":
		return missingParam("AccountAlias")
	case len(alias) < minAccountAliasLength:
		return validationFailure("AccountAlias", alias, "Member must have length greater than or equal to 3")
	case len(alias) > maxAccountAliasLength:
		return validationFailure("AccountAlias", alias, "Member must have length less than or equal to 63")
	case !accountAliasPattern.MatchString(alias):
		return validationFailure("AccountAlias", alias, "Member must satisfy regular expression pattern: ^[a-z0-9]([a-z0-9]|-(?!-)){1,61}[a-z0-9]$")
	}

	return nil
}

// CreateAccountAlias handles the CreateAccountAlias action.
func (s *Service) CreateAccountAlias(w http.ResponseWriter, r *http.Request) {
	alias := getFormValue(r, "AccountAlias")
	if !checkParams(w, validateAccountAlias(alias)) {
		return
	}

	if err := s.storage.CreateAccountAlias(r.Context(), alias); err != nil {
		handleIAMError(w, err)

		return
	}

	writeIAMXMLResponse(w, CreateAccountAliasResponse{ResponseMetadata: newMetadata()})
}

// DeleteAccountAlias handles the DeleteAccountAlias action.
func (s *Service) DeleteAccountAlias(w http.ResponseWriter, r *http.Request) {
	alias := getFormValue(r, "AccountAlias")
	if !checkParams(w, validateAccountAlias(alias)) {
		return
	}

	if err := s.storage.DeleteAccountAlias(r.Context(), alias); err != nil {
		handleIAMError(w, err)

		return
	}

	writeIAMXMLResponse(w, DeleteAccountAliasResponse{ResponseMetadata: newMetadata()})
}

// ListAccountAliases handles the ListAccountAliases action.
func (s *Service) ListAccountAliases(w http.ResponseWriter, r *http.Request) {
	if !checkPageRequest(w, r) {
		return
	}

	aliases, err := s.storage.ListAccountAliases(r.Context())
	if err != nil {
		handleIAMError(w, err)

		return
	}

	writeIAMXMLResponse(w, ListAccountAliasesResponse{
		ListAccountAliasesResult: ListAccountAliasesResult{AccountAliases: Members[string]{Items: aliases}},
		ResponseMetadata:         newMetadata(),
	})
}

// GetAccountSummary handles the GetAccountSummary action.
func (s *Service) GetAccountSummary(w http.ResponseWriter, r *http.Request) {
	summary, err := s.storage.AccountSummary(r.Context())
	if err != nil {
		handleIAMError(w, err)

		return
	}

	keys := slices.SortedFunc(maps.Keys(summary), strings.Compare)
	entries := make([]SummaryEntry, 0, len(keys))

	for _, key := range keys {
		entries = append(entries, SummaryEntry{Key: key, Value: summary[key]})
	}

	writeIAMXMLResponse(w, GetAccountSummaryResponse{
		GetAccountSummaryResult: GetAccountSummaryResult{SummaryMap: SummaryMap{Entries: entries}},
		ResponseMetadata:        newMetadata(),
	})
}
