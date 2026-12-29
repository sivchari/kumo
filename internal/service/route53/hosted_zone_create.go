package route53

import (
	"net/http"
	"strings"
	"unicode/utf8"
)

// The documented limits of a CreateHostedZone request. Those of a domain name
// are in bytes, the dots between its labels included.
const (
	maxCallerReferenceLength = 128
	maxDomainNameLength      = 255
	maxLabelLength           = 63
)

// checkCreateRequest returns the error of a CreateHostedZone request that no
// zone can be made of. Its VPC is checked by validVPC.
func checkCreateRequest(req *CreateHostedZoneRequest) error {
	switch {
	case req.Name == "":
		return invalidInput("Name is required")
	case req.CallerReference == "":
		return invalidInput("CallerReference is required")
	case utf8.RuneCountInString(req.CallerReference) > maxCallerReferenceLength:
		return invalidInput("CallerReference is longer than %d characters", maxCallerReferenceLength)
	case utf8.RuneCountInString(req.config().Comment) > maxCommentLength:
		return invalidInput("The comment is longer than %d characters", maxCommentLength)
	case !validZoneName(req.Name):
		return &apiError{http.StatusBadRequest, "InvalidDomainName", "The domain name is not valid: " + req.Name}
	}

	return nil
}

// validZoneName reports whether name can be the name of a hosted zone, by the
// "DNS domain name format" page: printable ASCII, other characters written as
// \ddd escapes, no "*" as the leftmost label, and labels and a whole name
// within their lengths.
func validZoneName(name string) bool {
	name = strings.TrimSuffix(name, ".")
	if strings.ContainsFunc(name, func(r rune) bool { return r <= ' ' || r > '~' }) {
		return false
	}

	labels := strings.Split(name, ".")
	length := len(labels) - 1

	for _, label := range labels {
		size := len(decodeOctalEscapes(label))
		if size == 0 || size > maxLabelLength {
			return false
		}

		length += size
	}

	return labels[0] != "*" && length <= maxDomainNameLength
}
