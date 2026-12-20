package kms

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"hash"
	"io"
	"maps"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/sivchari/kumo/internal/service"
)

// Grant limits and identifier formats from the AWS KMS API reference and the
// "Quotas" page of the KMS developer guide.
const (
	// maxGrantsPerKey is the AWS quota of grants on one KMS key.
	maxGrantsPerKey = 50000
	// grantIDLength is the length of a grant ID: 64 lowercase hex characters.
	grantIDLength = 64
	// defaultGrantPageSize is the page size of ListGrants and ListRetirableGrants.
	defaultGrantPageSize = 50

	grantTokenPrefix           = "kumo-grant-token/1/"
	grantMarkerPrefix          = "grants/1/"
	retirableGrantMarkerPrefix = "retirable-grants/1/"

	msgAliasesNotSupported = "Key Aliases are not supported for this operation."
	msgDryRun              = "The request would have succeeded, but the DryRun option is set."
	msgInvalidGrantToken   = "The specified grant token is not valid."

	keyUsageKeyAgreement           KeyUsage = "KEY_AGREEMENT"
	keyUsageEncapsulateDecapsulate KeyUsage = "ENCAPSULATE_DECAPSULATE"

	keyFamilySymmetric  = "symmetric"
	keyFamilyAsymmetric = "asymmetric"
	keyFamilyHMAC       = "HMAC"
)

// The GrantOperation enum values.
const (
	opDecrypt                             = "Decrypt"
	opEncrypt                             = "Encrypt"
	opGenerateDataKey                     = "GenerateDataKey"
	opGenerateDataKeyWithoutPlaintext     = "GenerateDataKeyWithoutPlaintext"
	opReEncryptFrom                       = "ReEncryptFrom"
	opReEncryptTo                         = "ReEncryptTo"
	opSign                                = "Sign"
	opVerify                              = "Verify"
	opGetPublicKey                        = "GetPublicKey"
	opCreateGrant                         = "CreateGrant"
	opRetireGrant                         = "RetireGrant"
	opDescribeKey                         = "DescribeKey"
	opGenerateDataKeyPair                 = "GenerateDataKeyPair"
	opGenerateDataKeyPairWithoutPlaintext = "GenerateDataKeyPairWithoutPlaintext"
	opGenerateMac                         = "GenerateMac"
	opVerifyMac                           = "VerifyMac"
	opDeriveSharedSecret                  = "DeriveSharedSecret"
	opEncapsulate                         = "Encapsulate"
	opDecapsulate                         = "Decapsulate"
)

// grantOperationOrder lists the GrantOperation enum in declaration order. Grants
// report their operations in this order whatever order the request used.
var grantOperationOrder = []string{
	opDecrypt,
	opEncrypt,
	opGenerateDataKey,
	opGenerateDataKeyWithoutPlaintext,
	opReEncryptFrom,
	opReEncryptTo,
	opSign,
	opVerify,
	opGetPublicKey,
	opCreateGrant,
	opRetireGrant,
	opDescribeKey,
	opGenerateDataKeyPair,
	opGenerateDataKeyPairWithoutPlaintext,
	opGenerateMac,
	opVerifyMac,
	opDeriveSharedSecret,
	opEncapsulate,
	opDecapsulate,
}

// grantOperationProfile is what a grant operation needs of the key it is
// granted on. An empty list places no requirement.
type grantOperationProfile struct {
	usages   []KeyUsage
	families []string
}

// grantOperationProfiles maps each GrantOperation to the key usage and key type
// that support it. CreateGrant, RetireGrant and DescribeKey are management
// operations that every key supports.
var grantOperationProfiles = map[string]grantOperationProfile{
	opDecrypt:                             {usages: []KeyUsage{KeyUsageEncryptDecrypt}},
	opEncrypt:                             {usages: []KeyUsage{KeyUsageEncryptDecrypt}},
	opReEncryptFrom:                       {usages: []KeyUsage{KeyUsageEncryptDecrypt}},
	opReEncryptTo:                         {usages: []KeyUsage{KeyUsageEncryptDecrypt}},
	opGenerateDataKey:                     {usages: []KeyUsage{KeyUsageEncryptDecrypt}, families: []string{keyFamilySymmetric}},
	opGenerateDataKeyWithoutPlaintext:     {usages: []KeyUsage{KeyUsageEncryptDecrypt}, families: []string{keyFamilySymmetric}},
	opGenerateDataKeyPair:                 {usages: []KeyUsage{KeyUsageEncryptDecrypt}, families: []string{keyFamilySymmetric}},
	opGenerateDataKeyPairWithoutPlaintext: {usages: []KeyUsage{KeyUsageEncryptDecrypt}, families: []string{keyFamilySymmetric}},
	opSign:                                {usages: []KeyUsage{KeyUsageSignVerify}, families: []string{keyFamilyAsymmetric}},
	opVerify:                              {usages: []KeyUsage{KeyUsageSignVerify}, families: []string{keyFamilyAsymmetric}},
	opGenerateMac:                         {usages: []KeyUsage{KeyUsageGenerateVerify}, families: []string{keyFamilyHMAC}},
	opVerifyMac:                           {usages: []KeyUsage{KeyUsageGenerateVerify}, families: []string{keyFamilyHMAC}},
	opDeriveSharedSecret:                  {usages: []KeyUsage{keyUsageKeyAgreement}, families: []string{keyFamilyAsymmetric}},
	opEncapsulate:                         {usages: []KeyUsage{keyUsageEncapsulateDecapsulate}, families: []string{keyFamilyAsymmetric}},
	opDecapsulate:                         {usages: []KeyUsage{keyUsageEncapsulateDecapsulate}, families: []string{keyFamilyAsymmetric}},
	opGetPublicKey: {
		usages:   []KeyUsage{KeyUsageEncryptDecrypt, KeyUsageSignVerify, keyUsageKeyAgreement, keyUsageEncapsulateDecapsulate},
		families: []string{keyFamilyAsymmetric},
	},
}

var (
	// principalARNPattern matches the ARNs KMS accepts as a grant principal:
	// accounts, IAM users and roles, assumed-role sessions and federated users.
	principalARNPattern = regexp.MustCompile(`^arn:aws[a-z-]*:(iam::[0-9]{12}:(root|user/.+|role/.+)|sts::[0-9]{12}:(assumed-role/.+|federated-user/.+))$`)
	// grantIDPattern matches the form of a grant ID.
	grantIDPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

// CreateGrantParams are the validated members of a CreateGrant request.
type CreateGrantParams struct {
	GranteePrincipal         string
	GranteeServicePrincipal  string
	RetiringPrincipal        string
	RetiringServicePrincipal string
	Operations               []string
	Constraints              *GrantConstraints
	Name                     string
	DryRun                   bool
}

// ListGrantsFilter narrows a ListGrants result. An empty field matches every grant.
type ListGrantsFilter struct {
	GrantID                 string
	GranteePrincipal        string
	GranteeServicePrincipal string
}

// GrantPage selects one page of a grant listing. An empty Marker starts at the
// first grant.
type GrantPage struct {
	Limit  int
	Marker string
}

// RetireGrantParams identify the grant to retire: by GrantToken, or by KeyID
// together with GrantID.
type RetireGrantParams struct {
	GrantToken string
	KeyID      string
	GrantID    string
	DryRun     bool
}

// grantOperationRank returns the position of operation in the GrantOperation enum.
func grantOperationRank(operation string) int {
	if i := slices.Index(grantOperationOrder, operation); i >= 0 {
		return i
	}

	return len(grantOperationOrder)
}

// isGrantOperation reports whether operation is a GrantOperation enum value.
func isGrantOperation(operation string) bool {
	return slices.Contains(grantOperationOrder, operation)
}

// canonicalGrantOperations returns operations de-duplicated and in enum order.
func canonicalGrantOperations(operations []string) []string {
	canonical := slices.Clone(operations)
	slices.SortStableFunc(canonical, func(a, b string) int { return grantOperationRank(a) - grantOperationRank(b) })

	return slices.Compact(canonical)
}

// grantOperationRefusal explains why key cannot carry a grant for operation, or
// returns "" when it can.
func grantOperationRefusal(key *Key, operation string) string {
	profile, ok := grantOperationProfiles[operation]
	if !ok {
		return ""
	}

	if len(profile.usages) > 0 && !slices.Contains(profile.usages, key.KeyUsage) {
		return fmt.Sprintf("Operation %s is not permitted in a grant on %s, whose KeyUsage is %s.", operation, key.Arn, key.KeyUsage)
	}

	if family := keyTypeFamily(key.KeySpec); len(profile.families) > 0 && !slices.Contains(profile.families, family) {
		return fmt.Sprintf("Operation %s is not permitted in a grant on %s, whose KeySpec %s is %s.", operation, key.Arn, key.KeySpec, family)
	}

	return ""
}

// isPrincipalARN reports whether principal is the ARN of an AWS principal.
func isPrincipalARN(principal string) bool {
	return principalARNPattern.MatchString(principal)
}

// isGrantID reports whether id has the form of a grant ID.
func isGrantID(id string) bool {
	return len(id) == grantIDLength && grantIDPattern.MatchString(id)
}

// isAliasIdentifier reports whether keyID names an alias by name or by ARN.
func isAliasIdentifier(keyID string) bool {
	return strings.HasPrefix(keyID, "alias/") || (strings.HasPrefix(keyID, "arn:") && strings.Contains(keyID, ":alias/"))
}

// isKeyARN reports whether id is the ARN of a KMS key.
func isKeyARN(id string) bool {
	parts := strings.SplitN(id, ":", 6)

	return len(parts) == 6 && parts[0] == "arn" && parts[2] == "kms" && strings.HasPrefix(parts[5], "key/") && len(parts[5]) > len("key/")
}

// retireAccessDeniedError is the authorization failure KMS answers when the
// grant a RetireGrant request names is not held, without disclosing whether
// the grant or its key exists.
func retireAccessDeniedError() error {
	return &ServiceError{
		Code: errAccessDenied,
		Message: fmt.Sprintf(
			"User: arn:aws:iam::%s:root is not authorized to perform: kms:%s on this resource because the resource does not exist in this Region, no resource-based policies allow access, or a resource-based policy explicitly denies access",
			service.AccountID(), opRetireGrant,
		),
	}
}

// clone returns a deep copy of g.
func (g *Grant) clone() *Grant {
	c := *g
	c.Operations = slices.Clone(g.Operations)

	if g.Constraints != nil {
		constraints := *g.Constraints
		constraints.EncryptionContextEquals = maps.Clone(g.Constraints.EncryptionContextEquals)
		constraints.EncryptionContextSubset = maps.Clone(g.Constraints.EncryptionContextSubset)
		c.Constraints = &constraints
	}

	return &c
}

// granteeIdentity is the principal reported and filtered as the grantee: the
// service principal for a grant created for an AWS service.
func (g *Grant) granteeIdentity() string {
	if g.GranteePrincipal != "" {
		return g.GranteePrincipal
	}

	return g.GranteeServicePrincipal
}

// listEntry projects g onto its ListGrants representation.
func (g *Grant) listEntry() GrantListEntry {
	return GrantListEntry{
		KeyID:                    g.KeyArn,
		GrantID:                  g.GrantID,
		Name:                     g.Name,
		CreationDate:             float64(g.CreationDate.Unix()),
		GranteePrincipal:         g.granteeIdentity(),
		RetiringPrincipal:        g.RetiringPrincipal,
		IssuingAccount:           g.IssuingAccount,
		Operations:               slices.Clone(g.Operations),
		Constraints:              g.Constraints,
		GranteeServicePrincipal:  g.GranteeServicePrincipal,
		RetiringServicePrincipal: g.RetiringServicePrincipal,
	}
}

// feedGrantHash adds a length-prefixed part to h so that two different part
// sequences never digest to the same bytes.
func feedGrantHash(h hash.Hash, part string) {
	_, _ = fmt.Fprintf(h, "%d:%s", len(part), part)
}

// feedGrantContext adds an encryption context to h in a stable order.
func feedGrantContext(h hash.Hash, label string, encryptionContext map[string]string) {
	feedGrantHash(h, label)

	for _, k := range slices.Sorted(maps.Keys(encryptionContext)) {
		feedGrantHash(h, k)
		feedGrantHash(h, encryptionContext[k])
	}
}

// fingerprint digests everything about g that came from its CreateGrant
// request, so that a retry of a named request can be recognized. The grant ID,
// creation date and grant tokens are excluded.
func (g *Grant) fingerprint() string {
	h := sha256.New()

	for _, part := range []string{
		"kms-grant", g.KeyID, g.Name, g.GranteePrincipal, g.GranteeServicePrincipal, g.RetiringPrincipal, g.RetiringServicePrincipal,
	} {
		feedGrantHash(h, part)
	}

	for _, operation := range canonicalGrantOperations(g.Operations) {
		feedGrantHash(h, operation)
	}

	var constraints GrantConstraints
	if g.Constraints != nil {
		constraints = *g.Constraints
	}

	feedGrantHash(h, constraints.SourceArn)
	feedGrantContext(h, "EncryptionContextEquals", constraints.EncryptionContextEquals)
	feedGrantContext(h, "EncryptionContextSubset", constraints.EncryptionContextSubset)

	return hex.EncodeToString(h.Sum(nil))
}

// derivedGrantID is the ID of a named grant. It is a function of the grant's
// parameters, so the same named grant has the same ID every time it is created,
// including after it was revoked.
func (g *Grant) derivedGrantID(region string) string {
	h := sha256.New()
	feedGrantHash(h, "kms-grant-id")
	feedGrantHash(h, region)
	feedGrantHash(h, g.fingerprint())

	return hex.EncodeToString(h.Sum(nil))
}

// newGrantID returns a random grant ID for a grant created without a name.
func newGrantID() (string, error) {
	id := make([]byte, grantIDLength/2)
	if _, err := io.ReadFull(rand.Reader, id); err != nil {
		return "", &ServiceError{Code: errDependencyTimeout, Message: "Failed to generate grant ID"}
	}

	return hex.EncodeToString(id), nil
}

// newGrantToken returns a grant token for grantID. Every call yields a distinct
// token and any token of a grant identifies that grant.
func newGrantToken(grantID string) (string, error) {
	nonce := make([]byte, 16)
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", &ServiceError{Code: errDependencyTimeout, Message: "Failed to generate grant token"}
	}

	return base64.StdEncoding.EncodeToString([]byte(grantTokenPrefix + grantID + "/" + hex.EncodeToString(nonce))), nil
}

// grantIDFromToken returns the ID of the grant a token names, or false when
// token is not a grant token this service issued.
func grantIDFromToken(token string) (string, bool) {
	decoded, err := base64.StdEncoding.DecodeString(token)
	if err != nil {
		return "", false
	}

	rest, ok := strings.CutPrefix(string(decoded), grantTokenPrefix)
	if !ok {
		return "", false
	}

	grantID, nonce, ok := strings.Cut(rest, "/")

	return grantID, ok && grantID != "" && nonce != ""
}

// encodeGrantMarker returns the opaque marker that resumes a listing after grantID.
func encodeGrantMarker(prefix, grantID string) string {
	return hex.EncodeToString([]byte(prefix + grantID))
}

// decodeGrantMarker returns the grant ID a marker resumes after.
func decodeGrantMarker(prefix, marker string) (string, bool) {
	decoded, err := hex.DecodeString(marker)
	if err != nil {
		return "", false
	}

	grantID, ok := strings.CutPrefix(string(decoded), prefix)

	return grantID, ok && grantID != ""
}

// resolveGrantKeyLocked resolves the key a grant operation names. Unlike other
// operations, grant operations take a key ID or key ARN but not an alias. The
// caller must hold s.mu.
func (s *MemoryStorage) resolveGrantKeyLocked(keyID string) (*Key, error) {
	if isAliasIdentifier(keyID) {
		return nil, &ServiceError{Code: errInvalidArn, Message: msgAliasesNotSupported}
	}

	if strings.HasPrefix(keyID, "arn:") && !isKeyARN(keyID) {
		return nil, &ServiceError{Code: errInvalidArn, Message: "The specified ARN is not valid: " + keyID + "."}
	}

	return s.getKeyLocked(keyID)
}

// grantIndex returns the position of the grant with grantID in key, or -1.
func (k *Key) grantIndex(grantID string) int {
	return slices.IndexFunc(k.Grants, func(g *Grant) bool { return g.GrantID == grantID })
}

// findGrantLocked returns the key holding the grant with grantID and the
// grant's position in it. The caller must hold s.mu.
func (s *MemoryStorage) findGrantLocked(grantID string) (*Key, int) {
	for _, key := range s.Keys {
		if i := key.grantIndex(grantID); i >= 0 {
			return key, i
		}
	}

	return nil, -1
}

// dryRunError is the refusal a DryRun request meets once it has passed every check.
func dryRunError() error {
	return &ServiceError{Code: errDryRunOperation, Message: msgDryRun}
}

// CreateGrant adds a grant to a key and returns it with the key's origin. A
// request carrying a Name that matches an existing grant's parameters returns
// that grant instead of creating another.
func (s *MemoryStorage) CreateGrant(_ context.Context, keyID string, params *CreateGrantParams) (*Grant, string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	key, err := s.resolveGrantKeyLocked(keyID)
	if err != nil {
		return nil, "", err
	}

	if err := requireEnabled(key); err != nil {
		return nil, "", err
	}

	for _, operation := range params.Operations {
		if reason := grantOperationRefusal(key, operation); reason != "" {
			return nil, "", &ServiceError{Code: errValidation, Message: reason}
		}
	}

	candidate := &Grant{
		KeyID:                    key.KeyID,
		KeyArn:                   key.Arn,
		IssuingAccount:           fmt.Sprintf("arn:aws:iam::%s:root", service.AccountID()),
		Name:                     params.Name,
		CreationDate:             time.Now(),
		GranteePrincipal:         params.GranteePrincipal,
		GranteeServicePrincipal:  params.GranteeServicePrincipal,
		RetiringPrincipal:        params.RetiringPrincipal,
		RetiringServicePrincipal: params.RetiringServicePrincipal,
		Operations:               canonicalGrantOperations(params.Operations),
		Constraints:              params.Constraints,
	}

	existing := key.namedGrantMatching(candidate)

	if existing == nil && len(key.Grants) >= maxGrantsPerKey {
		return nil, "", &ServiceError{Code: errLimitExceeded, Message: fmt.Sprintf("Grants per key quota exceeded: %s already has %d grants.", key.Arn, len(key.Grants))}
	}

	if params.DryRun {
		return nil, "", dryRunError()
	}

	if existing != nil {
		return existing.clone(), key.Origin, nil
	}

	candidate.GrantID, err = s.grantIDFor(candidate)
	if err != nil {
		return nil, "", err
	}

	key.Grants = append(key.Grants, candidate)

	s.saveLocked()

	return candidate.clone(), key.Origin, nil
}

// namedGrantMatching returns the grant on k that was created with the same name
// and parameters as candidate, or nil.
func (k *Key) namedGrantMatching(candidate *Grant) *Grant {
	if candidate.Name == "" {
		return nil
	}

	fingerprint := candidate.fingerprint()

	for _, g := range k.Grants {
		if g.Name == candidate.Name && g.fingerprint() == fingerprint {
			return g
		}
	}

	return nil
}

// grantIDFor returns the ID of a grant about to be created.
func (s *MemoryStorage) grantIDFor(g *Grant) (string, error) {
	if g.Name != "" {
		return g.derivedGrantID(s.region), nil
	}

	return newGrantID()
}

// ListGrants returns one page of the grants on a key that match filter, ordered
// by grant ID, and the marker of the next page when more remain.
func (s *MemoryStorage) ListGrants(_ context.Context, keyID string, filter *ListGrantsFilter, page GrantPage) ([]*Grant, string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	key, err := s.resolveGrantKeyLocked(keyID)
	if err != nil {
		return nil, "", err
	}

	matched := make([]*Grant, 0, len(key.Grants))

	for _, g := range key.Grants {
		if filter.GrantID != "" && g.GrantID != filter.GrantID {
			continue
		}

		if filter.GranteePrincipal != "" && g.granteeIdentity() != filter.GranteePrincipal {
			continue
		}

		if filter.GranteeServicePrincipal != "" && g.GranteeServicePrincipal != filter.GranteeServicePrincipal {
			continue
		}

		matched = append(matched, g)
	}

	return paginateGrants(matched, page, grantMarkerPrefix)
}

// ListRetirableGrants returns one page of the grants, across all keys, whose
// retiring principal or retiring service principal matches.
func (s *MemoryStorage) ListRetirableGrants(_ context.Context, retiringPrincipal, retiringServicePrincipal string, page GrantPage) ([]*Grant, string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	var matched []*Grant

	for _, key := range s.Keys {
		for _, g := range key.Grants {
			if retiringPrincipal != "" && g.RetiringPrincipal != retiringPrincipal {
				continue
			}

			if retiringServicePrincipal != "" && g.RetiringServicePrincipal != retiringServicePrincipal {
				continue
			}

			matched = append(matched, g)
		}
	}

	return paginateGrants(matched, page, retirableGrantMarkerPrefix)
}

// paginateGrants orders grants by ID and returns the page that follows
// page.Marker. A marker resumes after the grant ID it names, so removing that
// grant between pages does not invalidate it.
func paginateGrants(grants []*Grant, page GrantPage, markerPrefix string) ([]*Grant, string, error) {
	sort.Slice(grants, func(i, j int) bool { return grants[i].GrantID < grants[j].GrantID })

	if page.Limit < 1 {
		page.Limit = defaultGrantPageSize
	}

	start := 0

	if page.Marker != "" {
		after, ok := decodeGrantMarker(markerPrefix, page.Marker)
		if !ok {
			return nil, "", &ServiceError{Code: errInvalidMarker}
		}

		start = sort.Search(len(grants), func(i int) bool { return grants[i].GrantID > after })
	}

	end := min(start+page.Limit, len(grants))
	listed := make([]*Grant, 0, end-start)

	for _, g := range grants[start:end] {
		listed = append(listed, g.clone())
	}

	if end == len(grants) {
		return listed, "", nil
	}

	return listed, encodeGrantMarker(markerPrefix, listed[len(listed)-1].GrantID), nil
}

// RetireGrant removes the grant the request identifies.
func (s *MemoryStorage) RetireGrant(_ context.Context, params *RetireGrantParams) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	key, index, err := s.locateGrantToRetireLocked(params)
	if err != nil {
		return err
	}

	if key.KeyState == KeyStatePendingDeletion {
		return &ServiceError{Code: errInvalidKeyState, Message: key.Arn + " is pending deletion."}
	}

	if params.DryRun {
		return dryRunError()
	}

	key.Grants = slices.Delete(key.Grants, index, index+1)

	s.saveLocked()

	return nil
}

// locateGrantToRetireLocked finds the grant a RetireGrant request identifies.
// Naming a grant by KeyId and GrantId that does not exist is an authorization
// failure, since KMS does not confirm that a grant exists to a caller that
// cannot retire it. A GrantToken identifies the grant, so one that names none
// is an invalid token. The caller must hold s.mu.
func (s *MemoryStorage) locateGrantToRetireLocked(params *RetireGrantParams) (*Key, int, error) {
	var (
		byIDKey, byTokenKey     *Key
		byIDIndex, byTokenIndex = -1, -1
	)

	if params.KeyID != "" && params.GrantID != "" {
		var err error

		byIDKey, byIDIndex, err = s.locateGrantByKeyAndIDLocked(params.KeyID, params.GrantID)
		if err != nil {
			return nil, 0, err
		}
	}

	if params.GrantToken != "" {
		grantID, ok := grantIDFromToken(params.GrantToken)
		if ok {
			byTokenKey, byTokenIndex = s.findGrantLocked(grantID)
		}

		if byTokenKey == nil {
			return nil, 0, &ServiceError{Code: errInvalidGrantToken, Message: msgInvalidGrantToken}
		}
	}

	switch {
	case byIDKey != nil && byTokenKey != nil && (byIDKey != byTokenKey || byIDIndex != byTokenIndex):
		return nil, 0, retireAccessDeniedError()
	case byIDKey != nil:
		return byIDKey, byIDIndex, nil
	default:
		return byTokenKey, byTokenIndex, nil
	}
}

// locateGrantByKeyAndIDLocked finds the grant grantID on the key whose ARN is
// keyARN. RetireGrant takes the key ARN only, so a key ID names no key.
func (s *MemoryStorage) locateGrantByKeyAndIDLocked(keyARN, grantID string) (*Key, int, error) {
	if !isGrantID(grantID) {
		return nil, 0, &ServiceError{Code: errInvalidGrantID, Message: "The specified GrantId is not valid: " + grantID + "."}
	}

	if !isKeyARN(keyARN) {
		return nil, 0, &ServiceError{Code: errNotFound, Message: "Invalid arn " + keyARN}
	}

	key, err := s.getKeyLocked(keyARN)
	if err != nil {
		return nil, 0, err
	}

	index := key.grantIndex(grantID)
	if index < 0 {
		return nil, 0, retireAccessDeniedError()
	}

	return key, index, nil
}

// RevokeGrant removes the grant grantID from the key keyID.
func (s *MemoryStorage) RevokeGrant(_ context.Context, keyID, grantID string, dryRun bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	key, err := s.resolveGrantKeyLocked(keyID)
	if err != nil {
		return err
	}

	if key.KeyState == KeyStatePendingDeletion {
		return &ServiceError{Code: errInvalidKeyState, Message: key.Arn + " is pending deletion."}
	}

	index := key.grantIndex(grantID)
	if index < 0 {
		return &ServiceError{Code: errNotFound, Message: "Grant ID " + grantID + " not found"}
	}

	if dryRun {
		return dryRunError()
	}

	key.Grants = slices.Delete(key.Grants, index, index+1)

	s.saveLocked()

	return nil
}
