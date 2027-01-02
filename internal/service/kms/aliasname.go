package kms

import (
	"fmt"
	"regexp"
	"strings"
)

const (
	maxAliasNameLength = 256
	// awsAliasPrefix names the aliases of AWS managed keys.
	awsAliasPrefix = aliasNamePrefix + "aws/"
)

// aliasNamePattern is the pattern of AliasName in the AWS KMS API reference.
var aliasNamePattern = regexp.MustCompile(`^alias/[a-zA-Z0-9/_-]+$`)

// checkAliasName rejects a name a customer cannot give an alias.
func checkAliasName(name string) error {
	var message string

	switch {
	case !strings.HasPrefix(name, aliasNamePrefix):
		message = "Alias must begin with '" + aliasNamePrefix + "'"
	case len(name) > maxAliasNameLength:
		return &ServiceError{Code: errValidation, Message: fmt.Sprintf("1 validation error detected: Value at 'aliasName' failed to satisfy constraint: Member must have length less than or equal to %d", maxAliasNameLength)}
	case !aliasNamePattern.MatchString(name):
		message = "Alias name " + name + " is not valid."
	case strings.HasPrefix(name, awsAliasPrefix):
		message = "Alias names that begin with " + awsAliasPrefix + " are reserved for AWS managed keys."
	default:
		return nil
	}

	return &ServiceError{Code: errInvalidAlias, Message: message}
}
