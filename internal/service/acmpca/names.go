package acmpca

import (
	"crypto/x509/pkix"
	"encoding/asn1"
	"net"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Distinguished-name attribute types.
var (
	oidCountry                    = asn1.ObjectIdentifier{2, 5, 4, 6}
	oidOrganization               = asn1.ObjectIdentifier{2, 5, 4, 10}
	oidOrganizationalUnit         = asn1.ObjectIdentifier{2, 5, 4, 11}
	oidDistinguishedNameQualifier = asn1.ObjectIdentifier{2, 5, 4, 46}
	oidState                      = asn1.ObjectIdentifier{2, 5, 4, 8}
	oidCommonName                 = asn1.ObjectIdentifier{2, 5, 4, 3}
	oidSerialNumber               = asn1.ObjectIdentifier{2, 5, 4, 5}
	oidLocality                   = asn1.ObjectIdentifier{2, 5, 4, 7}
	oidTitle                      = asn1.ObjectIdentifier{2, 5, 4, 12}
	oidSurname                    = asn1.ObjectIdentifier{2, 5, 4, 4}
	oidGivenName                  = asn1.ObjectIdentifier{2, 5, 4, 42}
	oidInitials                   = asn1.ObjectIdentifier{2, 5, 4, 43}
	oidPseudonym                  = asn1.ObjectIdentifier{2, 5, 4, 65}
	oidGenerationQualifier        = asn1.ObjectIdentifier{2, 5, 4, 44}
)

// Context-specific tags of the GeneralName choices (RFC 5280, 4.2.1.6).
const (
	tagOtherName     = 0
	tagRfc822Name    = 1
	tagDNSName       = 2
	tagDirectoryName = 4
	tagEdiPartyName  = 5
	tagURI           = 6
	tagIPAddress     = 7
	tagRegisteredID  = 8
)

// ipv4Length is the length of an IPv4 address in a general name.
const ipv4Length = 4

// subjectField is one attribute of a distinguished name together with the
// longest value the API accepts.
type subjectField struct {
	name      string
	oid       asn1.ObjectIdentifier
	value     string
	maxLength int
	printable bool
}

// subjectFields lists the attributes of s in the order they appear in the
// distinguished name, the standard ones before the custom attributes.
func subjectFields(s *ASN1Subject) []subjectField {
	return []subjectField{
		{"Country", oidCountry, s.Country, 2, true},
		{"Organization", oidOrganization, s.Organization, 64, false},
		{"OrganizationalUnit", oidOrganizationalUnit, s.OrganizationalUnit, 64, false},
		{"DistinguishedNameQualifier", oidDistinguishedNameQualifier, s.DistinguishedNameQualifier, 64, true},
		{"State", oidState, s.State, 128, false},
		{"CommonName", oidCommonName, s.CommonName, 64, false},
		{"SerialNumber", oidSerialNumber, s.SerialNumber, 64, true},
		{"Locality", oidLocality, s.Locality, 128, false},
		{"Title", oidTitle, s.Title, 64, false},
		{"Surname", oidSurname, s.Surname, 40, false},
		{"GivenName", oidGivenName, s.GivenName, 16, false},
		{"Initials", oidInitials, s.Initials, 5, false},
		{"Pseudonym", oidPseudonym, s.Pseudonym, 128, false},
		{"GenerationQualifier", oidGenerationQualifier, s.GenerationQualifier, 3, false},
	}
}

// maxCustomAttributes is the most custom attributes a subject can have.
const maxCustomAttributes = 150

// Character sets the API accepts for the PrintableString attributes.
var (
	countryPattern   = regexp.MustCompile(`^[A-Za-z]{2}$`)
	printablePattern = regexp.MustCompile(`^[a-zA-Z0-9'()+,\-.?:/= ]*$`)
)

// validateSubject checks the attribute values of s.
func validateSubject(s *ASN1Subject) error {
	standard := false

	for _, f := range subjectFields(s) {
		if f.value == "" {
			continue
		}

		standard = true

		if utf8.RuneCountInString(f.value) > f.maxLength {
			return newError(errInvalidArgs, "Subject %s must be at most %d characters", f.name, f.maxLength)
		}

		if f.printable && !printablePattern.MatchString(f.value) {
			return newError(errInvalidArgs, "Subject %s contains characters that are not allowed", f.name)
		}
	}

	if s.Country != "" && !countryPattern.MatchString(s.Country) {
		return newError(errInvalidArgs, "Subject Country must be a two-letter country code")
	}

	if standard && len(s.CustomAttributes) > 0 {
		return newError(errInvalidArgs, "Subject CustomAttributes cannot be combined with standard attributes")
	}

	if len(s.CustomAttributes) > maxCustomAttributes {
		return newError(errInvalidArgs, "Subject CustomAttributes must have at most %d entries", maxCustomAttributes)
	}

	return nil
}

// isEmptySubject reports whether s sets no attribute.
func isEmptySubject(s *ASN1Subject) bool {
	if s == nil {
		return true
	}

	for _, f := range subjectFields(s) {
		if f.value != "" {
			return false
		}
	}

	return len(s.CustomAttributes) == 0
}

// subjectDER encodes s as a DER distinguished name.
func subjectDER(s *ASN1Subject) ([]byte, error) {
	if err := validateSubject(s); err != nil {
		return nil, err
	}

	var seq pkix.RDNSequence

	for _, f := range subjectFields(s) {
		if f.value == "" {
			continue
		}

		tag := asn1.TagUTF8String
		if f.printable {
			tag = asn1.TagPrintableString
		}

		seq = append(seq, pkix.RelativeDistinguishedNameSET{attributeOf(f.oid, tag, f.value)})
	}

	for _, attr := range s.CustomAttributes {
		oid, err := parseOID(attr.ObjectIdentifier)
		if err != nil {
			return nil, err
		}

		seq = append(seq, pkix.RelativeDistinguishedNameSET{attributeOf(oid, asn1.TagUTF8String, attr.Value)})
	}

	der, err := asn1.Marshal(seq)
	if err != nil {
		return nil, newError(errInvalidArgs, "Subject cannot be encoded: %v", err)
	}

	return der, nil
}

// attributeOf returns a distinguished-name attribute with a string value of
// the given ASN.1 string type.
func attributeOf(oid asn1.ObjectIdentifier, tag int, value string) pkix.AttributeTypeAndValue {
	return pkix.AttributeTypeAndValue{Type: oid, Value: asn1.RawValue{Tag: tag, Bytes: []byte(value)}}
}

// oidPattern is the shape the API accepts for an object identifier.
var oidPattern = regexp.MustCompile(`^[012]\.(\d|[0-3]\d)(\.\d+){0,126}$`)

// parseOID parses a dotted-decimal object identifier.
func parseOID(s string) (asn1.ObjectIdentifier, error) {
	if !oidPattern.MatchString(s) {
		return nil, newError(errInvalidArgs, "Invalid object identifier %q", s)
	}

	parts := strings.Split(s, ".")
	oid := make(asn1.ObjectIdentifier, 0, len(parts))

	for _, part := range parts {
		n, err := strconv.Atoi(part)
		if err != nil {
			return nil, newError(errInvalidArgs, "Invalid object identifier %q", s)
		}

		oid = append(oid, n)
	}

	return oid, nil
}

// contextValue returns a context-specific ASN.1 value.
func contextValue(tag int, compound bool, content []byte) asn1.RawValue {
	return asn1.RawValue{Class: asn1.ClassContextSpecific, Tag: tag, IsCompound: compound, Bytes: content}
}

// utf8String returns the DER encoding of a UTF8String.
func utf8String(s string) ([]byte, error) {
	der, err := asn1.MarshalWithParams(s, "utf8")
	if err != nil {
		return nil, newError(errInvalidArgs, "Value %q cannot be encoded: %v", s, err)
	}

	return der, nil
}

// encodeGeneralName encodes the one member that gn sets.
func encodeGeneralName(gn *GeneralName) (asn1.RawValue, error) {
	encoders := []struct {
		set    bool
		encode func() (asn1.RawValue, error)
	}{
		{gn.DNSName != "", func() (asn1.RawValue, error) { return contextValue(tagDNSName, false, []byte(gn.DNSName)), nil }},
		{gn.Rfc822Name != "", func() (asn1.RawValue, error) { return contextValue(tagRfc822Name, false, []byte(gn.Rfc822Name)), nil }},
		{gn.UniformResourceIdentifier != "", func() (asn1.RawValue, error) {
			return contextValue(tagURI, false, []byte(gn.UniformResourceIdentifier)), nil
		}},
		{gn.IPAddress != "", func() (asn1.RawValue, error) { return encodeIPAddress(gn.IPAddress) }},
		{gn.RegisteredID != "", func() (asn1.RawValue, error) { return encodeRegisteredID(gn.RegisteredID) }},
		{gn.DirectoryName != nil, func() (asn1.RawValue, error) { return encodeDirectoryName(gn.DirectoryName) }},
		{gn.OtherName != nil, func() (asn1.RawValue, error) { return encodeOtherName(gn.OtherName) }},
		{gn.EdiPartyName != nil, func() (asn1.RawValue, error) { return encodeEdiPartyName(gn.EdiPartyName) }},
	}

	var selected func() (asn1.RawValue, error)

	count := 0

	for _, e := range encoders {
		if e.set {
			selected = e.encode
			count++
		}
	}

	if count != 1 {
		return asn1.RawValue{}, newError(errInvalidArgs, "A GeneralName must set exactly one member")
	}

	return selected()
}

// encodeIPAddress encodes an IP address general name.
func encodeIPAddress(s string) (asn1.RawValue, error) {
	ip := net.ParseIP(s)
	if ip == nil {
		return asn1.RawValue{}, newError(errInvalidArgs, "Invalid IP address %q", s)
	}

	if v4 := ip.To4(); len(v4) == ipv4Length {
		ip = v4
	}

	return contextValue(tagIPAddress, false, ip), nil
}

// encodeRegisteredID encodes a registered identifier general name.
func encodeRegisteredID(s string) (asn1.RawValue, error) {
	oid, err := parseOID(s)
	if err != nil {
		return asn1.RawValue{}, err
	}

	content, err := oidContent(oid)
	if err != nil {
		return asn1.RawValue{}, err
	}

	return contextValue(tagRegisteredID, false, content), nil
}

// oidContent returns the content octets of an object identifier.
func oidContent(oid asn1.ObjectIdentifier) ([]byte, error) {
	der, err := asn1.Marshal(oid)
	if err != nil {
		return nil, newError(errInvalidArgs, "Invalid object identifier %s: %v", oid, err)
	}

	var raw asn1.RawValue
	if _, err := asn1.Unmarshal(der, &raw); err != nil {
		return nil, newError(errInvalidArgs, "Invalid object identifier %s: %v", oid, err)
	}

	return raw.Bytes, nil
}

// encodeDirectoryName encodes a directory name general name.
func encodeDirectoryName(s *ASN1Subject) (asn1.RawValue, error) {
	der, err := subjectDER(s)
	if err != nil {
		return asn1.RawValue{}, err
	}

	return contextValue(tagDirectoryName, true, der), nil
}

// encodeOtherName encodes an other-name general name.
func encodeOtherName(o *OtherName) (asn1.RawValue, error) {
	oid, err := parseOID(o.TypeID)
	if err != nil {
		return asn1.RawValue{}, err
	}

	oidDER, err := asn1.Marshal(oid)
	if err != nil {
		return asn1.RawValue{}, newError(errInvalidArgs, "Invalid object identifier %s: %v", oid, err)
	}

	value, err := utf8String(o.Value)
	if err != nil {
		return asn1.RawValue{}, err
	}

	wrapped, err := asn1.Marshal(contextValue(0, true, value))
	if err != nil {
		return asn1.RawValue{}, newError(errInvalidArgs, "OtherName cannot be encoded: %v", err)
	}

	return contextValue(tagOtherName, true, append(oidDER, wrapped...)), nil
}

// encodeEdiPartyName encodes an EDI party name general name.
func encodeEdiPartyName(e *EdiPartyName) (asn1.RawValue, error) {
	var content []byte

	if e.NameAssigner != "" {
		assigner, err := utf8String(e.NameAssigner)
		if err != nil {
			return asn1.RawValue{}, err
		}

		wrapped, err := asn1.Marshal(contextValue(0, true, assigner))
		if err != nil {
			return asn1.RawValue{}, newError(errInvalidArgs, "EdiPartyName cannot be encoded: %v", err)
		}

		content = append(content, wrapped...)
	}

	party, err := utf8String(e.PartyName)
	if err != nil {
		return asn1.RawValue{}, err
	}

	wrapped, err := asn1.Marshal(contextValue(1, true, party))
	if err != nil {
		return asn1.RawValue{}, newError(errInvalidArgs, "EdiPartyName cannot be encoded: %v", err)
	}

	return contextValue(tagEdiPartyName, true, append(content, wrapped...)), nil
}

// sanExtension encodes a subject alternative name extension.
func sanExtension(names []GeneralName) (pkix.Extension, error) {
	values := make([]asn1.RawValue, 0, len(names))

	for i := range names {
		value, err := encodeGeneralName(&names[i])
		if err != nil {
			return pkix.Extension{}, err
		}

		values = append(values, value)
	}

	der, err := asn1.Marshal(values)
	if err != nil {
		return pkix.Extension{}, newError(errInvalidArgs, "SubjectAlternativeNames cannot be encoded: %v", err)
	}

	return pkix.Extension{Id: oidExtSAN, Value: der}, nil
}
