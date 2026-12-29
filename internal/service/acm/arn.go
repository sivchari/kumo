package acm

import (
	"fmt"
	"regexp"
	"strings"
)

// Bounds of a CertificateArn in the API reference.
const (
	minARNLength = 20
	maxARNLength = 2048
)

// certificateARNPattern is the pattern of a CertificateArn in the API
// reference.
// https://docs.aws.amazon.com/acm/latest/APIReference/API_DescribeCertificate.html
var certificateARNPattern = regexp.MustCompile(`^arn:[\w+=/,.@-]+:acm:[\w+=/,.@-]*:[0-9]+:[\w+=,.@-]+(/[\w+=,.@-]+)*$`)

// authorityARNPattern is the pattern of a CertificateAuthorityArn in the API
// reference.
// https://docs.aws.amazon.com/acm/latest/APIReference/API_RequestCertificate.html
var authorityARNPattern = regexp.MustCompile(`^arn:[\w+=/,.@-]+:acm-pca:[\w+=/,.@-]*:[0-9]+:[\w+=,.@-]+(/[\w+=,.@-]+)*$`)

// checkCertificateARN fails a CertificateArn that is missing or does not have
// the documented form with a ValidationException, and an ACM ARN of something
// else than a certificate with an InvalidArnException.
func checkCertificateARN(arn string) error {
	switch {
	case arn == "":
		return &Error{Code: errInvalidParameter, Message: "CertificateArn is required"}
	case len(arn) < minARNLength || len(arn) > maxARNLength || !certificateARNPattern.MatchString(arn):
		return &Error{Code: errInvalidParameter, Message: fmt.Sprintf("CertificateArn %q is not an ARN", arn)}
	}

	// The pattern leaves six colon-separated parts, the last the resource.
	if !strings.HasPrefix(strings.SplitN(arn, ":", 6)[5], "certificate/") {
		return &Error{Code: errInvalidArn, Message: arn + " is not a valid ARN"}
	}

	return nil
}
