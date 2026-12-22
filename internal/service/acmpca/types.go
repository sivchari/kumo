// Package acmpca provides AWS Private CA (ACM PCA) emulation for kumo.
package acmpca

import (
	"encoding/base64"
	"errors"
	"fmt"
	"math"
	"strconv"
	"time"

	"github.com/fxamacker/cbor/v2"

	"github.com/sivchari/kumo/internal/service"
)

// The JSON 1.1 and Smithy RPC v2 CBOR protocols share one model (see codec.go),
// so the `cbor` tags name the members of both. The `json` tags, on the types a
// snapshot holds, name the keys of the KUMO_DATA_DIR file only.

// Error is an AWS Private CA error with its exception name as the code.
type Error = service.CodedError

// Timestamp is a time that AWS Private CA sends as epoch seconds: a number in
// JSON and a tag-1 value in CBOR.
type Timestamp time.Time

// timestampTagNumber is the CBOR tag for an epoch-based date/time.
const timestampTagNumber = 1

// nanosPerSecond scales the fraction of a second to nanoseconds.
const nanosPerSecond = 1e9

// epochSeconds returns t as seconds since the Unix epoch.
//
// The seconds and the fraction are converted apart: nanoseconds since the
// epoch overflow an int64 after the year 2262, which a certificate can exceed.
func (t Timestamp) epochSeconds() float64 {
	return float64(time.Time(t).Unix()) + float64(time.Time(t).Nanosecond())/nanosPerSecond
}

// MarshalJSON implements json.Marshaler.
func (t Timestamp) MarshalJSON() ([]byte, error) {
	return strconv.AppendFloat(nil, t.epochSeconds(), 'f', -1, 64), nil
}

// UnmarshalJSON implements json.Unmarshaler.
func (t *Timestamp) UnmarshalJSON(data []byte) error {
	seconds, err := strconv.ParseFloat(string(data), 64)
	if err != nil {
		return fmt.Errorf("invalid timestamp %q: %w", data, err)
	}

	whole, fraction := math.Modf(seconds)
	*t = Timestamp(time.Unix(int64(whole), int64(math.Round(fraction*nanosPerSecond))).UTC())

	return nil
}

// MarshalCBOR implements cbor.Marshaler.
func (t Timestamp) MarshalCBOR() ([]byte, error) {
	data, err := cbor.Marshal(cbor.Tag{Number: timestampTagNumber, Content: t.epochSeconds()})
	if err != nil {
		return nil, fmt.Errorf("failed to marshal timestamp: %w", err)
	}

	return data, nil
}

// timestampOf returns a pointer to t as a Timestamp, or nil for the zero time.
func timestampOf(t time.Time) *Timestamp {
	if t.IsZero() {
		return nil
	}

	ts := Timestamp(t)

	return &ts
}

// Blob is a binary member. It is a byte string in CBOR and a base64 string in
// JSON; the codec turns the latter into a CBOR text string first, so decoding
// accepts both.
type Blob []byte

// errBlobType is returned for a blob member that is neither bytes nor text.
var errBlobType = errors.New("acmpca: blob must be a byte string or a base64 string")

// UnmarshalCBOR implements cbor.Unmarshaler.
func (b *Blob) UnmarshalCBOR(data []byte) error {
	var v any
	if err := cbor.Unmarshal(data, &v); err != nil {
		return fmt.Errorf("failed to unmarshal blob: %w", err)
	}

	switch val := v.(type) {
	case []byte:
		*b = val
	case string:
		decoded, err := base64.StdEncoding.DecodeString(val)
		if err != nil {
			return fmt.Errorf("invalid base64 blob: %w", err)
		}

		*b = decoded
	case nil:
		*b = nil
	default:
		return errBlobType
	}

	return nil
}

// Empty is the output of an operation that returns no members.
type Empty struct{}

// ASN1Subject is the X.500 distinguished name of a certificate.
type ASN1Subject struct {
	CommonName                 string            `cbor:"CommonName,omitempty"                 json:"commonName,omitempty"`
	Country                    string            `cbor:"Country,omitempty"                    json:"country,omitempty"`
	CustomAttributes           []CustomAttribute `cbor:"CustomAttributes,omitempty"           json:"customAttributes,omitempty"`
	DistinguishedNameQualifier string            `cbor:"DistinguishedNameQualifier,omitempty" json:"distinguishedNameQualifier,omitempty"`
	GenerationQualifier        string            `cbor:"GenerationQualifier,omitempty"        json:"generationQualifier,omitempty"`
	GivenName                  string            `cbor:"GivenName,omitempty"                  json:"givenName,omitempty"`
	Initials                   string            `cbor:"Initials,omitempty"                   json:"initials,omitempty"`
	Locality                   string            `cbor:"Locality,omitempty"                   json:"locality,omitempty"`
	Organization               string            `cbor:"Organization,omitempty"               json:"organization,omitempty"`
	OrganizationalUnit         string            `cbor:"OrganizationalUnit,omitempty"         json:"organizationalUnit,omitempty"`
	Pseudonym                  string            `cbor:"Pseudonym,omitempty"                  json:"pseudonym,omitempty"`
	SerialNumber               string            `cbor:"SerialNumber,omitempty"               json:"serialNumber,omitempty"`
	State                      string            `cbor:"State,omitempty"                      json:"state,omitempty"`
	Surname                    string            `cbor:"Surname,omitempty"                    json:"surname,omitempty"`
	Title                      string            `cbor:"Title,omitempty"                      json:"title,omitempty"`
}

// CustomAttribute is an extra distinguished-name attribute.
type CustomAttribute struct {
	ObjectIdentifier string `cbor:"ObjectIdentifier" json:"objectIdentifier"`
	Value            string `cbor:"Value"            json:"value"`
}

// KeyUsage is the set of key usage bits of a certificate or CSR.
type KeyUsage struct {
	CRLSign          bool `cbor:"CRLSign,omitempty"          json:"crlSign,omitempty"`
	DataEncipherment bool `cbor:"DataEncipherment,omitempty" json:"dataEncipherment,omitempty"`
	DecipherOnly     bool `cbor:"DecipherOnly,omitempty"     json:"decipherOnly,omitempty"`
	DigitalSignature bool `cbor:"DigitalSignature,omitempty" json:"digitalSignature,omitempty"`
	EncipherOnly     bool `cbor:"EncipherOnly,omitempty"     json:"encipherOnly,omitempty"`
	KeyAgreement     bool `cbor:"KeyAgreement,omitempty"     json:"keyAgreement,omitempty"`
	KeyCertSign      bool `cbor:"KeyCertSign,omitempty"      json:"keyCertSign,omitempty"`
	KeyEncipherment  bool `cbor:"KeyEncipherment,omitempty"  json:"keyEncipherment,omitempty"`
	NonRepudiation   bool `cbor:"NonRepudiation,omitempty"   json:"nonRepudiation,omitempty"`
}

// EdiPartyName is an EDI party name general name.
type EdiPartyName struct {
	PartyName    string `cbor:"PartyName"              json:"partyName"`
	NameAssigner string `cbor:"NameAssigner,omitempty" json:"nameAssigner,omitempty"`
}

// OtherName is a general name of a type that has its own object identifier.
type OtherName struct {
	TypeID string `cbor:"TypeId" json:"typeId"`
	Value  string `cbor:"Value"  json:"value"`
}

// GeneralName is one X.509 general name; exactly one member is set.
type GeneralName struct {
	DirectoryName             *ASN1Subject  `cbor:"DirectoryName,omitempty"             json:"directoryName,omitempty"`
	DNSName                   string        `cbor:"DnsName,omitempty"                   json:"dnsName,omitempty"`
	EdiPartyName              *EdiPartyName `cbor:"EdiPartyName,omitempty"              json:"ediPartyName,omitempty"`
	IPAddress                 string        `cbor:"IpAddress,omitempty"                 json:"ipAddress,omitempty"`
	OtherName                 *OtherName    `cbor:"OtherName,omitempty"                 json:"otherName,omitempty"`
	RegisteredID              string        `cbor:"RegisteredId,omitempty"              json:"registeredId,omitempty"`
	Rfc822Name                string        `cbor:"Rfc822Name,omitempty"                json:"rfc822Name,omitempty"`
	UniformResourceIdentifier string        `cbor:"UniformResourceIdentifier,omitempty" json:"uniformResourceIdentifier,omitempty"`
}

// AccessMethod names how an AccessDescription location is used.
type AccessMethod struct {
	AccessMethodType       string `cbor:"AccessMethodType,omitempty"       json:"accessMethodType,omitempty"`
	CustomObjectIdentifier string `cbor:"CustomObjectIdentifier,omitempty" json:"customObjectIdentifier,omitempty"`
}

// AccessDescription is one entry of the subject information access extension.
type AccessDescription struct {
	AccessLocation *GeneralName  `cbor:"AccessLocation" json:"accessLocation"`
	AccessMethod   *AccessMethod `cbor:"AccessMethod"   json:"accessMethod"`
}

// CsrExtensions are the extensions added to the CA's own CSR.
type CsrExtensions struct {
	KeyUsage                 *KeyUsage           `cbor:"KeyUsage,omitempty"                 json:"keyUsage,omitempty"`
	SubjectInformationAccess []AccessDescription `cbor:"SubjectInformationAccess,omitempty" json:"subjectInformationAccess,omitempty"`
}

// CertificateAuthorityConfiguration is the key, signing and subject setup of a CA.
type CertificateAuthorityConfiguration struct {
	CsrExtensions    *CsrExtensions `cbor:"CsrExtensions,omitempty" json:"csrExtensions,omitempty"`
	KeyAlgorithm     string         `cbor:"KeyAlgorithm"            json:"keyAlgorithm"`
	SigningAlgorithm string         `cbor:"SigningAlgorithm"        json:"signingAlgorithm"`
	Subject          *ASN1Subject   `cbor:"Subject"                 json:"subject"`
}

// CrlDistributionPointExtensionConfiguration controls the CDP extension.
type CrlDistributionPointExtensionConfiguration struct {
	OmitExtension *bool `cbor:"OmitExtension" json:"omitExtension"`
}

// CrlConfiguration is the CRL half of a revocation configuration.
type CrlConfiguration struct {
	CrlDistributionPointExtensionConfiguration *CrlDistributionPointExtensionConfiguration `cbor:"CrlDistributionPointExtensionConfiguration,omitempty" json:"crlDistributionPointExtensionConfiguration,omitempty"`
	CrlType                                    string                                      `cbor:"CrlType,omitempty"                                    json:"crlType,omitempty"`
	CustomCname                                string                                      `cbor:"CustomCname,omitempty"                                json:"customCname,omitempty"`
	CustomPath                                 string                                      `cbor:"CustomPath,omitempty"                                 json:"customPath,omitempty"`
	Enabled                                    *bool                                       `cbor:"Enabled"                                              json:"enabled"`
	ExpirationInDays                           *int32                                      `cbor:"ExpirationInDays,omitempty"                           json:"expirationInDays,omitempty"`
	S3BucketName                               string                                      `cbor:"S3BucketName,omitempty"                               json:"s3BucketName,omitempty"`
	S3ObjectACL                                string                                      `cbor:"S3ObjectAcl,omitempty"                                json:"s3ObjectAcl,omitempty"`
}

// OcspConfiguration is the OCSP half of a revocation configuration.
type OcspConfiguration struct {
	Enabled         *bool  `cbor:"Enabled"                   json:"enabled"`
	OcspCustomCname string `cbor:"OcspCustomCname,omitempty" json:"ocspCustomCname,omitempty"`
}

// RevocationConfiguration holds the CRL and OCSP settings of a CA.
type RevocationConfiguration struct {
	CrlConfiguration  *CrlConfiguration  `cbor:"CrlConfiguration,omitempty"  json:"crlConfiguration,omitempty"`
	OcspConfiguration *OcspConfiguration `cbor:"OcspConfiguration,omitempty" json:"ocspConfiguration,omitempty"`
}

// ServiceAffiliation marks a CA as affiliated to an AWS service.
type ServiceAffiliation struct {
	ServiceAffiliationCode string `cbor:"ServiceAffiliationCode,omitempty"`
}

// Tag is a key-value label of a CA.
type Tag struct {
	Key   string  `cbor:"Key"             json:"key"`
	Value *string `cbor:"Value,omitempty" json:"value,omitempty"`
}

// CertificateAuthority describes a private CA.
type CertificateAuthority struct {
	Arn                               string                             `cbor:"Arn"                                         json:"arn"`
	CertificateAuthorityConfiguration *CertificateAuthorityConfiguration `cbor:"CertificateAuthorityConfiguration,omitempty" json:"certificateAuthorityConfiguration,omitempty"`
	CreatedAt                         *Timestamp                         `cbor:"CreatedAt,omitempty"                         json:"createdAt,omitempty"`
	KeyStorageSecurityStandard        string                             `cbor:"KeyStorageSecurityStandard,omitempty"        json:"keyStorageSecurityStandard,omitempty"`
	LastStateChangeAt                 *Timestamp                         `cbor:"LastStateChangeAt,omitempty"                 json:"lastStateChangeAt,omitempty"`
	NotAfter                          *Timestamp                         `cbor:"NotAfter,omitempty"                          json:"notAfter,omitempty"`
	NotBefore                         *Timestamp                         `cbor:"NotBefore,omitempty"                         json:"notBefore,omitempty"`
	OwnerAccount                      string                             `cbor:"OwnerAccount,omitempty"                      json:"ownerAccount,omitempty"`
	RestorableUntil                   *Timestamp                         `cbor:"RestorableUntil,omitempty"                   json:"restorableUntil,omitempty"`
	RevocationConfiguration           *RevocationConfiguration           `cbor:"RevocationConfiguration,omitempty"           json:"revocationConfiguration,omitempty"`
	Serial                            string                             `cbor:"Serial,omitempty"                            json:"serial,omitempty"`
	Status                            string                             `cbor:"Status,omitempty"                            json:"status,omitempty"`
	Type                              string                             `cbor:"Type,omitempty"                              json:"type,omitempty"`
	UsageMode                         string                             `cbor:"UsageMode,omitempty"                         json:"usageMode,omitempty"`
}

// Permission is a permission granted to an AWS service principal on a CA.
type Permission struct {
	Actions                 []string   `cbor:"Actions,omitempty"                 json:"actions,omitempty"`
	CertificateAuthorityArn string     `cbor:"CertificateAuthorityArn,omitempty" json:"certificateAuthorityArn,omitempty"`
	CreatedAt               *Timestamp `cbor:"CreatedAt,omitempty"               json:"createdAt,omitempty"`
	Principal               string     `cbor:"Principal,omitempty"               json:"principal,omitempty"`
	SourceAccount           string     `cbor:"SourceAccount,omitempty"           json:"sourceAccount,omitempty"`
}

// Validity is a point in time or a span of time, as interpreted by Type.
type Validity struct {
	Type  string `cbor:"Type"`
	Value *int64 `cbor:"Value"`
}

// PolicyQualifierInfo is a qualifier of a certificate policy.
type PolicyQualifierInfo struct {
	PolicyQualifierID string     `cbor:"PolicyQualifierId"`
	Qualifier         *Qualifier `cbor:"Qualifier"`
}

// Qualifier holds the CPS URI of a policy qualifier.
type Qualifier struct {
	CPSURI string `cbor:"CpsUri"`
}

// PolicyInformation is one certificate policy.
type PolicyInformation struct {
	CertPolicyID     string                `cbor:"CertPolicyId"`
	PolicyQualifiers []PolicyQualifierInfo `cbor:"PolicyQualifiers,omitempty"`
}

// CustomExtension is an extension passed through as-is.
type CustomExtension struct {
	Critical         *bool  `cbor:"Critical,omitempty"`
	ObjectIdentifier string `cbor:"ObjectIdentifier"`
	Value            string `cbor:"Value"`
}

// ExtendedKeyUsage is one extended key usage, named or by object identifier.
type ExtendedKeyUsage struct {
	ExtendedKeyUsageObjectIdentifier string `cbor:"ExtendedKeyUsageObjectIdentifier,omitempty"`
	ExtendedKeyUsageType             string `cbor:"ExtendedKeyUsageType,omitempty"`
}

// Extensions are X.509 extensions supplied through the API.
type Extensions struct {
	CertificatePolicies     []PolicyInformation `cbor:"CertificatePolicies,omitempty"`
	CustomExtensions        []CustomExtension   `cbor:"CustomExtensions,omitempty"`
	ExtendedKeyUsage        []ExtendedKeyUsage  `cbor:"ExtendedKeyUsage,omitempty"`
	KeyUsage                *KeyUsage           `cbor:"KeyUsage,omitempty"`
	SubjectAlternativeNames []GeneralName       `cbor:"SubjectAlternativeNames,omitempty"`
}

// APIPassthrough is the certificate information supplied through the API.
type APIPassthrough struct {
	Extensions *Extensions  `cbor:"Extensions,omitempty"`
	Subject    *ASN1Subject `cbor:"Subject,omitempty"`
}

// CreateCertificateAuthorityInput is the input of CreateCertificateAuthority.
type CreateCertificateAuthorityInput struct {
	CertificateAuthorityConfiguration *CertificateAuthorityConfiguration `cbor:"CertificateAuthorityConfiguration"`
	CertificateAuthorityType          string                             `cbor:"CertificateAuthorityType"`
	IdempotencyToken                  string                             `cbor:"IdempotencyToken,omitempty"`
	KeyStorageSecurityStandard        string                             `cbor:"KeyStorageSecurityStandard,omitempty"`
	RevocationConfiguration           *RevocationConfiguration           `cbor:"RevocationConfiguration,omitempty"`
	ServiceAffiliation                *ServiceAffiliation                `cbor:"ServiceAffiliation,omitempty"`
	Tags                              []Tag                              `cbor:"Tags,omitempty"`
	UsageMode                         string                             `cbor:"UsageMode,omitempty"`
}

// CreateCertificateAuthorityOutput is the output of CreateCertificateAuthority.
type CreateCertificateAuthorityOutput struct {
	CertificateAuthorityArn string `cbor:"CertificateAuthorityArn"`
}

// DescribeCertificateAuthorityInput is the input of DescribeCertificateAuthority.
type DescribeCertificateAuthorityInput struct {
	CertificateAuthorityArn string `cbor:"CertificateAuthorityArn"`
}

// DescribeCertificateAuthorityOutput is the output of DescribeCertificateAuthority.
type DescribeCertificateAuthorityOutput struct {
	CertificateAuthority *CertificateAuthority `cbor:"CertificateAuthority"`
}

// ListCertificateAuthoritiesInput is the input of ListCertificateAuthorities.
type ListCertificateAuthoritiesInput struct {
	MaxResults    *int32 `cbor:"MaxResults,omitempty"`
	NextToken     string `cbor:"NextToken,omitempty"`
	ResourceOwner string `cbor:"ResourceOwner,omitempty"`
}

// ListCertificateAuthoritiesOutput is the output of ListCertificateAuthorities.
type ListCertificateAuthoritiesOutput struct {
	CertificateAuthorities []CertificateAuthority `cbor:"CertificateAuthorities"`
	NextToken              string                 `cbor:"NextToken,omitempty"`
}

// UpdateCertificateAuthorityInput is the input of UpdateCertificateAuthority.
type UpdateCertificateAuthorityInput struct {
	CertificateAuthorityArn string                   `cbor:"CertificateAuthorityArn"`
	RevocationConfiguration *RevocationConfiguration `cbor:"RevocationConfiguration,omitempty"`
	Status                  string                   `cbor:"Status,omitempty"`
}

// DeleteCertificateAuthorityInput is the input of DeleteCertificateAuthority.
type DeleteCertificateAuthorityInput struct {
	CertificateAuthorityArn     string `cbor:"CertificateAuthorityArn"`
	PermanentDeletionTimeInDays *int32 `cbor:"PermanentDeletionTimeInDays,omitempty"`
}

// RestoreCertificateAuthorityInput is the input of RestoreCertificateAuthority.
type RestoreCertificateAuthorityInput struct {
	CertificateAuthorityArn string `cbor:"CertificateAuthorityArn"`
}

// GetCertificateAuthorityCsrInput is the input of GetCertificateAuthorityCsr.
type GetCertificateAuthorityCsrInput struct {
	CertificateAuthorityArn string `cbor:"CertificateAuthorityArn"`
}

// GetCertificateAuthorityCsrOutput is the output of GetCertificateAuthorityCsr.
type GetCertificateAuthorityCsrOutput struct {
	Csr string `cbor:"Csr"`
}

// ImportCertificateAuthorityCertificateInput is the input of ImportCertificateAuthorityCertificate.
type ImportCertificateAuthorityCertificateInput struct {
	Certificate             Blob   `cbor:"Certificate"`
	CertificateAuthorityArn string `cbor:"CertificateAuthorityArn"`
	CertificateChain        Blob   `cbor:"CertificateChain,omitempty"`
}

// GetCertificateAuthorityCertificateInput is the input of GetCertificateAuthorityCertificate.
type GetCertificateAuthorityCertificateInput struct {
	CertificateAuthorityArn string `cbor:"CertificateAuthorityArn"`
}

// GetCertificateAuthorityCertificateOutput is the output of GetCertificateAuthorityCertificate.
type GetCertificateAuthorityCertificateOutput struct {
	Certificate      string `cbor:"Certificate,omitempty"`
	CertificateChain string `cbor:"CertificateChain,omitempty"`
}

// IssueCertificateInput is the input of IssueCertificate.
type IssueCertificateInput struct {
	APIPassthrough          *APIPassthrough `cbor:"ApiPassthrough,omitempty"`
	CertificateAuthorityArn string          `cbor:"CertificateAuthorityArn"`
	Csr                     Blob            `cbor:"Csr"`
	IdempotencyToken        string          `cbor:"IdempotencyToken,omitempty"`
	ReturnValues            string          `cbor:"ReturnValues,omitempty"`
	SigningAlgorithm        string          `cbor:"SigningAlgorithm"`
	TemplateArn             string          `cbor:"TemplateArn,omitempty"`
	Validity                *Validity       `cbor:"Validity"`
	ValidityNotBefore       *Validity       `cbor:"ValidityNotBefore,omitempty"`
}

// IssueCertificateOutput is the output of IssueCertificate.
type IssueCertificateOutput struct {
	Certificate      string `cbor:"Certificate,omitempty"`
	CertificateArn   string `cbor:"CertificateArn"`
	CertificateChain string `cbor:"CertificateChain,omitempty"`
}

// GetCertificateInput is the input of GetCertificate.
type GetCertificateInput struct {
	CertificateArn          string `cbor:"CertificateArn"`
	CertificateAuthorityArn string `cbor:"CertificateAuthorityArn"`
}

// GetCertificateOutput is the output of GetCertificate.
type GetCertificateOutput struct {
	Certificate      string `cbor:"Certificate"`
	CertificateChain string `cbor:"CertificateChain,omitempty"`
}

// RevokeCertificateInput is the input of RevokeCertificate.
type RevokeCertificateInput struct {
	CertificateAuthorityArn string `cbor:"CertificateAuthorityArn"`
	CertificateSerial       string `cbor:"CertificateSerial"`
	RevocationReason        string `cbor:"RevocationReason"`
}

// CreateCertificateAuthorityAuditReportInput is the input of CreateCertificateAuthorityAuditReport.
type CreateCertificateAuthorityAuditReportInput struct {
	AuditReportResponseFormat string `cbor:"AuditReportResponseFormat"`
	CertificateAuthorityArn   string `cbor:"CertificateAuthorityArn"`
	S3BucketName              string `cbor:"S3BucketName"`
}

// CreateCertificateAuthorityAuditReportOutput is the output of CreateCertificateAuthorityAuditReport.
type CreateCertificateAuthorityAuditReportOutput struct {
	AuditReportID string `cbor:"AuditReportId"`
	S3Key         string `cbor:"S3Key"`
}

// DescribeCertificateAuthorityAuditReportInput is the input of DescribeCertificateAuthorityAuditReport.
type DescribeCertificateAuthorityAuditReportInput struct {
	AuditReportID           string `cbor:"AuditReportId"`
	CertificateAuthorityArn string `cbor:"CertificateAuthorityArn"`
}

// DescribeCertificateAuthorityAuditReportOutput is the output of DescribeCertificateAuthorityAuditReport.
type DescribeCertificateAuthorityAuditReportOutput struct {
	AuditReportStatus string     `cbor:"AuditReportStatus"`
	CreatedAt         *Timestamp `cbor:"CreatedAt,omitempty"`
	S3BucketName      string     `cbor:"S3BucketName,omitempty"`
	S3Key             string     `cbor:"S3Key,omitempty"`
}

// CreatePermissionInput is the input of CreatePermission.
type CreatePermissionInput struct {
	Actions                 []string `cbor:"Actions"`
	CertificateAuthorityArn string   `cbor:"CertificateAuthorityArn"`
	Principal               string   `cbor:"Principal"`
	SourceAccount           string   `cbor:"SourceAccount,omitempty"`
}

// DeletePermissionInput is the input of DeletePermission.
type DeletePermissionInput struct {
	CertificateAuthorityArn string `cbor:"CertificateAuthorityArn"`
	Principal               string `cbor:"Principal"`
	SourceAccount           string `cbor:"SourceAccount,omitempty"`
}

// ListPermissionsInput is the input of ListPermissions.
type ListPermissionsInput struct {
	CertificateAuthorityArn string `cbor:"CertificateAuthorityArn"`
	MaxResults              *int32 `cbor:"MaxResults,omitempty"`
	NextToken               string `cbor:"NextToken,omitempty"`
}

// ListPermissionsOutput is the output of ListPermissions.
type ListPermissionsOutput struct {
	NextToken   string       `cbor:"NextToken,omitempty"`
	Permissions []Permission `cbor:"Permissions"`
}

// PutPolicyInput is the input of PutPolicy.
type PutPolicyInput struct {
	Policy      string `cbor:"Policy"`
	ResourceArn string `cbor:"ResourceArn"`
}

// GetPolicyInput is the input of GetPolicy.
type GetPolicyInput struct {
	ResourceArn string `cbor:"ResourceArn"`
}

// GetPolicyOutput is the output of GetPolicy.
type GetPolicyOutput struct {
	Policy string `cbor:"Policy"`
}

// DeletePolicyInput is the input of DeletePolicy.
type DeletePolicyInput struct {
	ResourceArn string `cbor:"ResourceArn"`
}

// TagCertificateAuthorityInput is the input of TagCertificateAuthority.
type TagCertificateAuthorityInput struct {
	CertificateAuthorityArn string `cbor:"CertificateAuthorityArn"`
	Tags                    []Tag  `cbor:"Tags"`
}

// UntagCertificateAuthorityInput is the input of UntagCertificateAuthority.
type UntagCertificateAuthorityInput struct {
	CertificateAuthorityArn string `cbor:"CertificateAuthorityArn"`
	Tags                    []Tag  `cbor:"Tags"`
}

// ListTagsInput is the input of ListTags.
type ListTagsInput struct {
	CertificateAuthorityArn string `cbor:"CertificateAuthorityArn"`
	MaxResults              *int32 `cbor:"MaxResults,omitempty"`
	NextToken               string `cbor:"NextToken,omitempty"`
}

// ListTagsOutput is the output of ListTags.
type ListTagsOutput struct {
	NextToken string `cbor:"NextToken,omitempty"`
	Tags      []Tag  `cbor:"Tags"`
}
