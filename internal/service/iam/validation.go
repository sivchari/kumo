package iam

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	maxNameLength   = 128
	maxPathLength   = 512
	maxArnLength    = 2048
	minArnLength    = 20
	minPageItems    = 1
	maxPageItems    = 1000
	nameConstraint  = `Member must satisfy regular expression pattern: [\w+=,.@-]+`
	pathConstraint  = `Member must satisfy regular expression pattern: (/)|(/[!-\u007F]+/)`
	pathPrefixRegex = `Member must satisfy regular expression pattern: /[!-\u007F]*`
	versionIDRegex  = `Member must satisfy regular expression pattern: v[1-9][0-9]*(\.[A-Za-z0-9-]*)?`

	maxDescriptionLength = 1000
	minSessionDuration   = 3600
	maxSessionDuration   = 43200
	thumbprintLength     = 40
	providerURLScheme    = "https://"

	minAccessKeyIDLength = 16
	maxAccessKeyIDLength = 128
	maxPasswordLength    = 128

	accessKeyIDConstraint = `Member must satisfy regular expression pattern: [\w]+`
	passwordConstraint    = `Member must satisfy regular expression pattern: [\u0009\u000A\u000D\` + `u0020-\` + `u00FF]+`
)

var (
	namePattern        = regexp.MustCompile(`^[\w+=,.@-]+$`)
	pathPattern        = regexp.MustCompile(`^(/|/[\x21-\x7e]+/)$`)
	pathPrefixPattern  = regexp.MustCompile(`^/[\x21-\x7e]*$`)
	versionIDPattern   = regexp.MustCompile(`^v[1-9]\d*(\.[A-Za-z0-9-]*)?$`)
	accessKeyIDPattern = regexp.MustCompile(`^\w+$`)
	passwordPattern    = regexp.MustCompile(`^[\x09\x0A\x0D\x20-\x{FF}]+$`)
)

// paramField converts a request parameter such as "GroupName" into the
// lowerCamel member name IAM quotes in validation messages ("groupName").
func paramField(param string) string {
	if param == "" {
		return param
	}

	return strings.ToLower(param[:1]) + param[1:]
}

// validationFailure builds the ValidationError IAM returns when one request
// member breaks a constraint.
func validationFailure(param, value, constraint string) *Error {
	return &Error{
		Code: errValidation,
		Message: fmt.Sprintf("1 validation error detected: Value '%s' at '%s' failed to satisfy constraint: %s",
			value, paramField(param), constraint),
	}
}

// missingParam builds the ValidationError IAM returns when a required member
// is absent.
func missingParam(param string) *Error {
	return &Error{
		Code: errValidation,
		Message: fmt.Sprintf("1 validation error detected: Value null at '%s' failed to satisfy constraint: Member must not be null",
			paramField(param)),
	}
}

// validateName checks a required IAM name (group, user or policy name).
func validateName(param, value string) *Error {
	return validateNameMax(param, value, maxNameLength)
}

// validateNameMax is validateName for a member whose length limit is below the
// general 128 characters, such as a role name.
func validateNameMax(param, value string, limit int) *Error {
	switch {
	case value == "":
		return missingParam(param)
	case len(value) > limit:
		return validationFailure(param, value, fmt.Sprintf("Member must have length less than or equal to %d", limit))
	case !namePattern.MatchString(value):
		return validationFailure(param, value, nameConstraint)
	}

	return nil
}

// validateOptionalNameMax checks a name that may be left out.
func validateOptionalNameMax(param, value string, limit int) *Error {
	if value == "" {
		return nil
	}

	return validateNameMax(param, value, limit)
}

// validateAccessKeyID checks a required access key ID.
func validateAccessKeyID(value string) *Error {
	switch {
	case value == "":
		return missingParam("AccessKeyId")
	case len(value) < minAccessKeyIDLength:
		return validationFailure("AccessKeyId", value, "Member must have length greater than or equal to 16")
	case len(value) > maxAccessKeyIDLength:
		return validationFailure("AccessKeyId", value, "Member must have length less than or equal to 128")
	case !accessKeyIDPattern.MatchString(value):
		return validationFailure("AccessKeyId", value, accessKeyIDConstraint)
	}

	return nil
}

// validatePassword checks the syntax of a console password; whether it meets
// the account password policy is checkPasswordPolicy's concern.
func validatePassword(value string) *Error {
	switch {
	case value == "":
		return missingParam("Password")
	case utf8.RuneCountInString(value) > maxPasswordLength:
		return validationFailure("Password", "****", "Member must have length less than or equal to 128")
	case !passwordPattern.MatchString(value):
		return validationFailure("Password", "****", passwordConstraint)
	}

	return nil
}

// parseOptionalBool reads a boolean member that may be left out.
func parseOptionalBool(param, value string) (*bool, *Error) {
	if value == "" {
		return nil, nil
	}

	b, err := strconv.ParseBool(value)
	if err != nil {
		return nil, validationFailure(param, value, "Member must be a boolean")
	}

	return &b, nil
}

// parseOptionalRange reads an integer member that may be left out and must lie
// within [lo, hi].
func parseOptionalRange(param, value string, lo, hi int) (*int, *Error) {
	if value == "" {
		return nil, nil
	}

	n, err := strconv.Atoi(value)
	if err != nil {
		return nil, validationFailure(param, value, "Member must be an integer")
	}

	switch {
	case n < lo:
		return nil, validationFailure(param, value, fmt.Sprintf("Member must have value greater than or equal to %d", lo))
	case n > hi:
		return nil, validationFailure(param, value, fmt.Sprintf("Member must have value less than or equal to %d", hi))
	}

	return &n, nil
}

// validatePath checks an optional entity path; an empty value means the default.
func validatePath(param, value string) *Error {
	switch {
	case value == "":
		return nil
	case len(value) > maxPathLength:
		return validationFailure(param, value, "Member must have length less than or equal to 512")
	case !pathPattern.MatchString(value):
		return validationFailure(param, value, pathConstraint)
	}

	return nil
}

// validateDescription checks an optional Description.
func validateDescription(value string) *Error {
	if utf8.RuneCountInString(value) > maxDescriptionLength {
		return validationFailure("Description", value, "Member must have length less than or equal to 1000")
	}

	return nil
}

// validateProviderURL checks the issuer URL of an OIDC provider.
func validateProviderURL(value string) *Error {
	if !strings.HasPrefix(value, providerURLScheme) {
		return &Error{Code: errInvalidInput, Message: "Invalid Open ID Connect Provider URL"}
	}

	return nil
}

// validateThumbprints checks that each certificate thumbprint of an OIDC
// provider has the length of a SHA-1 hash in hex.
func validateThumbprints(thumbprints []string) *Error {
	for i, t := range thumbprints {
		if utf8.RuneCountInString(t) != thumbprintLength {
			return validationFailure(fmt.Sprintf("thumbprintList.%d.member", i+1), t, "Member must have length equal to 40")
		}
	}

	return nil
}

// validatePathPrefix checks an optional PathPrefix filter.
func validatePathPrefix(value string) *Error {
	switch {
	case value == "":
		return nil
	case len(value) > maxPathLength:
		return validationFailure("PathPrefix", value, "Member must have length less than or equal to 512")
	case !pathPrefixPattern.MatchString(value):
		return validationFailure("PathPrefix", value, pathPrefixRegex)
	}

	return nil
}

// validatePolicyArn checks a required policy ARN.
func validatePolicyArn(value string) *Error {
	return validateArn("PolicyArn", value)
}

// validateOptionalArn checks a member holding an ARN that may be left out.
func validateOptionalArn(param, value string) *Error {
	if value == "" {
		return nil
	}

	return validateArn(param, value)
}

// validateArn checks a required member holding an ARN.
func validateArn(param, value string) *Error {
	switch {
	case value == "":
		return missingParam(param)
	case len(value) < minArnLength:
		return validationFailure(param, value, "Member must have length greater than or equal to 20")
	case len(value) > maxArnLength:
		return validationFailure(param, value, "Member must have length less than or equal to 2048")
	case !strings.HasPrefix(value, "arn:"):
		return &Error{Code: errInvalidInput, Message: fmt.Sprintf("ARN %s is not valid.", value)}
	}

	return nil
}

// validateVersionID checks a required policy version ID.
func validateVersionID(value string) *Error {
	switch {
	case value == "":
		return missingParam("VersionId")
	case !versionIDPattern.MatchString(value):
		return validationFailure("VersionId", value, versionIDRegex)
	}

	return nil
}

// parsePageRequest reads the Marker and MaxItems members of a paginated call.
func parsePageRequest(marker, maxItems string) (PageRequest, *Error) {
	req := PageRequest{Marker: marker}
	if maxItems == "" {
		return req, nil
	}

	n, err := strconv.Atoi(maxItems)
	if err != nil {
		return PageRequest{}, validationFailure("MaxItems", maxItems, "Member must be an integer")
	}

	switch {
	case n < minPageItems:
		return PageRequest{}, validationFailure("MaxItems", maxItems, "Member must have value greater than or equal to 1")
	case n > maxPageItems:
		return PageRequest{}, validationFailure("MaxItems", maxItems, "Member must have value less than or equal to 1000")
	}

	req.MaxItems = n

	return req, nil
}
