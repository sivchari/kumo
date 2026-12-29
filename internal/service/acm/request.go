package acm

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
)

// Limits of the RequestCertificate request.
// https://docs.aws.amazon.com/acm/latest/APIReference/API_RequestCertificate.html
const (
	// maxDomainNameLength limits DomainName, which becomes the common name.
	maxDomainNameLength          = 64
	maxSubjectAlternativeNameLen = 253
	// maxDomainNames counts DomainName and the other names, each once.
	maxDomainNames            = 100
	maxIdempotencyTokenLength = 32
	// idempotencyWindow is how long an IdempotencyToken stands for the
	// certificate it requested.
	idempotencyWindow = time.Hour
)

var (
	// domainNamePattern is the API reference's pattern of a domain name, with
	// its lookaheads, which regexp does not have, written as character classes.
	domainNamePattern = regexp.MustCompile(
		`^(\*\.)?([A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?\.)+[A-Za-z0-9][A-Za-z0-9-]{0,61}[A-Za-z0-9]$`)
	idempotencyTokenPattern = regexp.MustCompile(`^\w+$`)
)

// requestToken is the certificate an IdempotencyToken requested.
type requestToken struct {
	CertificateArn string    `json:"certificateArn"`
	At             time.Time `json:"at"`
}

// Values of ValidationMethod and of the members of Options and ManagedBy.
const (
	validationMethodEmail = "EMAIL"
	validationMethodHTTP  = "HTTP"
	optionEnabled         = "ENABLED"
	optionDisabled        = "DISABLED"
	managedByCloudFront   = "CLOUDFRONT"
)

// checkRequest fails a RequestCertificate request whose members are not what
// the API reference allows.
func checkRequest(req *RequestCertificateInput) error {
	if err := checkDomainNames(req.DomainName, req.SubjectAlternativeNames); err != nil {
		return err
	}

	if token := req.IdempotencyToken; token != "" &&
		(len(token) > maxIdempotencyTokenLength || !idempotencyTokenPattern.MatchString(token)) {
		return invalidRequest(fmt.Sprintf("IdempotencyToken must be 1 to %d letters, digits or underscores", maxIdempotencyTokenLength))
	}

	if arn := req.CertificateAuthorityArn; arn != "" &&
		(len(arn) < minARNLength || len(arn) > maxARNLength || !authorityARNPattern.MatchString(arn)) {
		return invalidRequest(fmt.Sprintf("CertificateAuthorityArn %q is not the ARN of a private CA", arn))
	}

	var options CertificateOptions
	if req.Options != nil {
		options = *req.Options
	}

	for _, member := range []struct {
		name, value string
		allowed     []string
	}{
		{"ValidationMethod", req.ValidationMethod, []string{validationMethodDNS, validationMethodEmail, validationMethodHTTP}},
		{"CertificateTransparencyLoggingPreference", options.CertificateTransparencyLoggingPreference, []string{optionEnabled, optionDisabled}},
		{"Export", options.Export, []string{optionEnabled, optionDisabled}},
		{"ManagedBy", req.ManagedBy, []string{managedByCloudFront}},
	} {
		if member.value != "" && !slices.Contains(member.allowed, member.value) {
			return invalidRequest(fmt.Sprintf("%s must be one of %s", member.name, strings.Join(member.allowed, ", ")))
		}
	}

	return checkValidationDomains(req)
}

func checkDomainNames(domainName string, others []string) error {
	switch {
	case domainName == "":
		return invalidRequest("DomainName is required")
	case len(domainName) > maxDomainNameLength:
		return invalidRequest(fmt.Sprintf("The first domain name can be no longer than %d characters.", maxDomainNameLength))
	}

	names := uniqueNames(domainName, others)
	if len(names) > maxDomainNames {
		return invalidRequest(fmt.Sprintf("A certificate can have at most %d domain names", maxDomainNames))
	}

	for _, name := range names {
		if len(name) > maxSubjectAlternativeNameLen || !domainNamePattern.MatchString(name) {
			return invalidRequest(fmt.Sprintf("%q is not a domain name", name))
		}
	}

	return nil
}

// checkValidationDomains fails a DomainValidationOptions entry for a name the
// certificate does not have, or whose ValidationDomain is neither that name
// nor a superdomain of it.
// https://docs.aws.amazon.com/acm/latest/APIReference/API_DomainValidationOption.html
func checkValidationDomains(req *RequestCertificateInput) error {
	names := uniqueNames(req.DomainName, req.SubjectAlternativeNames)

	for _, option := range req.DomainValidationOptions {
		if !slices.ContainsFunc(names, func(name string) bool { return strings.EqualFold(name, option.DomainName) }) {
			return invalidValidationOptions(fmt.Sprintf(
				"The domain specified in ValidationOptions, %s, is not the PrimaryDomain or part of SubjectAlternativeNames.",
				option.DomainName))
		}

		domain, validationDomain := strings.ToLower(option.DomainName), strings.ToLower(option.ValidationDomain)
		if domain != validationDomain && !strings.HasSuffix(domain, "."+validationDomain) {
			return invalidValidationOptions(fmt.Sprintf(
				"The validation domain, %s, must be a superdomain of the requested domain, %s.",
				option.ValidationDomain, option.DomainName))
		}
	}

	return nil
}

func invalidRequest(message string) error {
	return &Error{Code: errInvalidParameter, Message: message}
}

func invalidValidationOptions(message string) error {
	return &Error{Code: errInvalidValidationOptions, Message: message}
}

// validationEmails returns the addresses ACM sends the validation of a name
// to: the five system addresses of the validation domain the request named,
// or else of the name without a leading www or wildcard.
// https://docs.aws.amazon.com/acm/latest/userguide/email-validation.html
func validationEmails(validationDomain string) []string {
	users := []string{"admin", "administrator", "hostmaster", "postmaster", "webmaster"}

	emails := make([]string, 0, len(users))
	for _, user := range users {
		emails = append(emails, user+"@"+validationDomain)
	}

	return emails
}

// defaultValidationDomain is name without a leading www or wildcard label.
func defaultValidationDomain(name string) string {
	return strings.TrimPrefix(strings.TrimPrefix(name, wildcardPrefix), "www.")
}

// publicOptions returns the options of a public certificate: those requested,
// with certificate transparency logging enabled and export disabled where the
// request says nothing.
func publicOptions(requested *CertificateOptions) *CertificateOptions {
	options := CertificateOptions{
		CertificateTransparencyLoggingPreference: optionEnabled,
		Export:                                   optionDisabled,
	}

	if requested != nil {
		if requested.CertificateTransparencyLoggingPreference != "" {
			options.CertificateTransparencyLoggingPreference = requested.CertificateTransparencyLoggingPreference
		}

		if requested.Export != "" {
			options.Export = requested.Export
		}
	}

	return &options
}
