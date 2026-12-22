package acmpca

import (
	"encoding/base64"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

// ListCertificateAuthorities resource owners.
const (
	resourceOwnerSelf   = "SELF"
	resourceOwnerOthers = "OTHER_ACCOUNTS"
)

// Page sizes: ListCertificateAuthorities returns at most 100 items per page
// although MaxResults may be up to 1000; the other lists return up to 1000.
const (
	maxListCertificateAuthorities = 100
	maxListItems                  = 1000
	defaultPageSize               = 100
)

// CRL and OCSP settings.
const (
	crlTypeComplete      = "COMPLETE"
	crlTypePartitioned   = "PARTITIONED"
	s3ACLPublicRead      = "PUBLIC_READ"
	s3ACLBucketOwnerFull = "BUCKET_OWNER_FULL_CONTROL"
	defaultCRLExpiryDays = 7
	maxCRLExpiryDays     = 5000
	protocolSeparator    = "://"
)

// maxCNAMELength is the longest CustomCname or CustomPath.
const maxCNAMELength = 253

// Shapes of the CRL configuration members.
var (
	bucketNamePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]{1,61}[a-z0-9]$`)
	cnamePattern      = regexp.MustCompile(`^[-a-zA-Z0-9;/?:@&=+$,%_.!~*()']*$`)
	customPathPattern = regexp.MustCompile(`^(/|[-a-zA-Z0-9;?:@&=+$,%_.!~*()']+(/[-a-zA-Z0-9;?:@&=+$,%_.!~*()']+)*)$`)
)

// createPlan is the validated, normalized form of a CreateCertificateAuthority request.
type createPlan struct {
	subject    []byte
	signing    signingSpec
	security   string
	usage      string
	revocation *RevocationConfiguration
	tags       []Tag
}

// planCreate validates a CreateCertificateAuthority request.
func planCreate(in *CreateCertificateAuthorityInput) (*createPlan, error) {
	cfg := in.CertificateAuthorityConfiguration
	if cfg == nil || cfg.Subject == nil {
		return nil, newError(errInvalidArgs, "CertificateAuthorityConfiguration with a Subject is required")
	}

	if in.CertificateAuthorityType != caTypeRoot && in.CertificateAuthorityType != caTypeSubordinate {
		return nil, newError(errInvalidArgs, "CertificateAuthorityType must be %s or %s", caTypeRoot, caTypeSubordinate)
	}

	signing, err := checkAlgorithms(cfg)
	if err != nil {
		return nil, err
	}

	if isEmptySubject(cfg.Subject) {
		return nil, newError(errInvalidArgs, "The Subject must set at least one attribute")
	}

	subject, err := subjectDER(cfg.Subject)
	if err != nil {
		return nil, err
	}

	if cfg.CsrExtensions != nil {
		if _, err := csrExtensions(cfg.CsrExtensions); err != nil {
			return nil, err
		}
	}

	return finishPlan(in, &createPlan{subject: subject, signing: signing})
}

// finishPlan validates the request members that are independent of the
// subject and algorithms.
func finishPlan(in *CreateCertificateAuthorityInput, plan *createPlan) (*createPlan, error) {
	err := checkToken(in.IdempotencyToken)
	if err != nil {
		return nil, err
	}

	if plan.usage, err = checkUsage(in); err != nil {
		return nil, err
	}

	if plan.security, err = checkSecurityStandard(in.KeyStorageSecurityStandard); err != nil {
		return nil, err
	}

	if plan.revocation, err = normalizeRevocation(in.RevocationConfiguration); err != nil {
		return nil, err
	}

	if plan.tags, err = mergeTags(nil, in.Tags); err != nil {
		return nil, err
	}

	return plan, nil
}

// checkAlgorithms validates the key and signing algorithms of a CA and that
// they belong to the same key family.
func checkAlgorithms(cfg *CertificateAuthorityConfiguration) (signingSpec, error) {
	key, ok := keySpecs[cfg.KeyAlgorithm]
	if !ok {
		return signingSpec{}, newError(errInvalidArgs, "KeyAlgorithm %q is not supported; supported algorithms are RSA_2048, RSA_3072, RSA_4096, EC_prime256v1, EC_secp384r1 and EC_secp521r1", cfg.KeyAlgorithm)
	}

	signing, ok := signingSpecs[cfg.SigningAlgorithm]
	if !ok {
		return signingSpec{}, newError(errInvalidArgs, "SigningAlgorithm %q is not supported", cfg.SigningAlgorithm)
	}

	if signing.family != key.family {
		return signingSpec{}, newError(errInvalidArgs, "SigningAlgorithm %s does not match KeyAlgorithm %s", cfg.SigningAlgorithm, cfg.KeyAlgorithm)
	}

	return signing, nil
}

// checkUsage validates the usage mode and service affiliation of a request.
func checkUsage(in *CreateCertificateAuthorityInput) (string, error) {
	if in.ServiceAffiliation != nil {
		return "", newError(errInvalidArgs, "Service-affiliated certificate authorities are not supported")
	}

	switch in.UsageMode {
	case "", usageGeneralPurpose:
		return usageGeneralPurpose, nil
	case usageShortLived:
		return usageShortLived, nil
	default:
		return "", newError(errInvalidArgs, "UsageMode %q is not supported", in.UsageMode)
	}
}

// checkSecurityStandard validates KeyStorageSecurityStandard and applies its default.
func checkSecurityStandard(standard string) (string, error) {
	switch standard {
	case "":
		return securityFIPS3, nil
	case securityFIPS2, securityFIPS3, securityCCPC:
		return standard, nil
	default:
		return "", newError(errInvalidArgs, "KeyStorageSecurityStandard %q is not valid", standard)
	}
}

// normalizeRevocation validates a revocation configuration and returns it
// with the defaults AWS reports: both mechanisms present, disabled unless
// configured.
func normalizeRevocation(rc *RevocationConfiguration) (*RevocationConfiguration, error) {
	if rc == nil {
		rc = &RevocationConfiguration{}
	}

	crl, err := normalizeCRL(rc.CrlConfiguration)
	if err != nil {
		return nil, err
	}

	ocsp, err := normalizeOCSP(rc.OcspConfiguration)
	if err != nil {
		return nil, err
	}

	return &RevocationConfiguration{CrlConfiguration: crl, OcspConfiguration: ocsp}, nil
}

// boolPtr returns a pointer to b.
func boolPtr(b bool) *bool { return &b }

// normalizeCRL validates and completes a CRL configuration.
func normalizeCRL(c *CrlConfiguration) (*CrlConfiguration, error) {
	if c == nil || c.Enabled == nil || !*c.Enabled {
		return disabledCRL(c)
	}

	out := *c

	if out.S3BucketName == "" {
		return nil, newError(errInvalidArgs, "S3BucketName is required to enable a CRL")
	}

	if !bucketNamePattern.MatchString(out.S3BucketName) {
		return nil, newError(errInvalidArgs, "S3BucketName %q is not a valid S3 bucket name", out.S3BucketName)
	}

	if err := checkCname(out.CustomCname); err != nil {
		return nil, err
	}

	if out.CustomPath != "" && (len(out.CustomPath) > maxCNAMELength || !customPathPattern.MatchString(out.CustomPath)) {
		return nil, newError(errInvalidArgs, "CustomPath %q is not valid", out.CustomPath)
	}

	return completeCRL(&out)
}

// disabledCRL returns the configuration of a CA without CRLs, rejecting other
// parameters.
func disabledCRL(c *CrlConfiguration) (*CrlConfiguration, error) {
	if c != nil && (c.CustomCname != "" || c.CustomPath != "" || c.S3BucketName != "" || c.ExpirationInDays != nil ||
		c.CrlType != "" || c.S3ObjectACL != "" || c.CrlDistributionPointExtensionConfiguration != nil) {
		return nil, newError(errInvalidArgs, "A configuration disabling CRLs must contain only Enabled=false")
	}

	return &CrlConfiguration{Enabled: boolPtr(false)}, nil
}

// completeCRL applies the defaults of an enabled CRL configuration.
func completeCRL(c *CrlConfiguration) (*CrlConfiguration, error) {
	if c.ExpirationInDays == nil {
		days := int32(defaultCRLExpiryDays)
		c.ExpirationInDays = &days
	}

	if *c.ExpirationInDays < 1 || *c.ExpirationInDays > maxCRLExpiryDays {
		return nil, newError(errInvalidArgs, "ExpirationInDays must be between 1 and %d", maxCRLExpiryDays)
	}

	switch c.CrlType {
	case "":
		c.CrlType = crlTypeComplete
	case crlTypeComplete, crlTypePartitioned:
	default:
		return nil, newError(errInvalidArgs, "CrlType %q is not valid", c.CrlType)
	}

	switch c.S3ObjectACL {
	case "":
		c.S3ObjectACL = s3ACLPublicRead
	case s3ACLPublicRead, s3ACLBucketOwnerFull:
	default:
		return nil, newError(errInvalidArgs, "S3ObjectAcl %q is not valid", c.S3ObjectACL)
	}

	if c.CrlDistributionPointExtensionConfiguration == nil {
		c.CrlDistributionPointExtensionConfiguration = &CrlDistributionPointExtensionConfiguration{OmitExtension: boolPtr(false)}
	}

	return c, nil
}

// normalizeOCSP validates and completes an OCSP configuration.
func normalizeOCSP(o *OcspConfiguration) (*OcspConfiguration, error) {
	if o == nil || o.Enabled == nil || !*o.Enabled {
		if o != nil && o.OcspCustomCname != "" {
			return nil, newError(errInvalidArgs, "A configuration disabling OCSP must contain only Enabled=false")
		}

		return &OcspConfiguration{Enabled: boolPtr(false)}, nil
	}

	if err := checkCname(o.OcspCustomCname); err != nil {
		return nil, err
	}

	out := *o

	return &out, nil
}

// checkCname rejects a custom CNAME that carries a protocol prefix or
// characters a URI cannot hold.
func checkCname(cname string) error {
	if strings.Contains(cname, protocolSeparator) {
		return newError(errInvalidArgs, "A custom CNAME must not include a protocol prefix such as http:// or https://")
	}

	if len(cname) > maxCNAMELength || !cnamePattern.MatchString(cname) {
		return newError(errInvalidArgs, "The custom CNAME %q is not valid", cname)
	}

	return nil
}

// Tag limits.
const (
	maxTags           = 50
	maxTagKeyLength   = 128
	maxTagValueLength = 256
	reservedTagPrefix = "aws:"
)

// tagPattern is the set of characters a tag key or value may contain.
var tagPattern = regexp.MustCompile(`^[\p{L}\p{Z}\p{N}_.:/=+\-@]*$`)

// validateTag checks one tag.
func validateTag(t Tag) error {
	if t.Key == "" || utf8.RuneCountInString(t.Key) > maxTagKeyLength {
		return newError(errInvalidTag, "A tag key must be between 1 and %d characters", maxTagKeyLength)
	}

	if strings.HasPrefix(strings.ToLower(t.Key), reservedTagPrefix) {
		return newError(errInvalidTag, "The tag key %q uses the reserved %q prefix", t.Key, reservedTagPrefix)
	}

	value := ""
	if t.Value != nil {
		value = *t.Value
	}

	if utf8.RuneCountInString(value) > maxTagValueLength {
		return newError(errInvalidTag, "A tag value must be at most %d characters", maxTagValueLength)
	}

	if !tagPattern.MatchString(t.Key) || !tagPattern.MatchString(value) {
		return newError(errInvalidTag, "The tag %q contains characters that are not allowed", t.Key)
	}

	return nil
}

// mergeTags adds tags to existing, replacing the value of a key already
// present, and enforces the per-CA limit.
func mergeTags(existing, tags []Tag) ([]Tag, error) {
	merged := append([]Tag(nil), existing...)

	for _, t := range tags {
		if err := validateTag(t); err != nil {
			return nil, err
		}

		replaced := false

		for i := range merged {
			if merged[i].Key == t.Key {
				merged[i] = t
				replaced = true

				break
			}
		}

		if !replaced {
			merged = append(merged, t)
		}
	}

	if len(merged) > maxTags {
		return nil, newError(errTooManyTags, "A certificate authority can have at most %d tags", maxTags)
	}

	return merged, nil
}

// paginate returns the page of items that NextToken selects, and the token of
// the following page. The token is the base64 offset of the next item.
func paginate[T any](items []T, maxResults *int32, token string, limit int) ([]T, string, error) {
	size := defaultPageSize

	if maxResults != nil {
		if *maxResults < 1 || int(*maxResults) > maxListItems {
			return nil, "", newError(errInvalidArgs, "MaxResults must be between 1 and %d", maxListItems)
		}

		size = int(*maxResults)
	}

	size = min(size, limit)

	start := 0

	if token != "" {
		decoded, err := base64.RawURLEncoding.DecodeString(token)
		if err != nil {
			return nil, "", newError(errInvalidNextToken, "The NextToken is not valid")
		}

		start, err = strconv.Atoi(string(decoded))
		if err != nil || start < 0 || start > len(items) {
			return nil, "", newError(errInvalidNextToken, "The NextToken is not valid")
		}
	}

	end := min(start+size, len(items))
	page := items[start:end]

	if page == nil {
		page = []T{}
	}

	next := ""
	if end < len(items) {
		next = base64.RawURLEncoding.EncodeToString([]byte(strconv.Itoa(end)))
	}

	return page, next, nil
}
