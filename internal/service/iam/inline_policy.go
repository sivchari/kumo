package iam

import (
	"fmt"
	"unicode"
)

// Quotas for the aggregate size of all inline policies of one IAM entity,
// counted in characters without white space.
const (
	maxUserInlinePolicySize  = 2048
	maxGroupInlinePolicySize = 5120
	maxRoleInlinePolicySize  = 10240
)

// Entity kinds as they appear in the quota error message.
const (
	inlinePolicyUser  = "user"
	inlinePolicyGroup = "group"
	inlinePolicyRole  = "role"
)

// policySize counts the characters of a policy document the way IAM measures
// it against its quotas: white space does not count.
func policySize(document string) int {
	n := 0

	for _, r := range document {
		if !unicode.IsSpace(r) {
			n++
		}
	}

	return n
}

// checkInlinePolicyQuota reports LimitExceeded when putting document as the
// inline policy policyName would push the aggregate size of the entity's inline
// policies over limit. An existing policy of the same name is replaced, so its
// size does not count.
func checkInlinePolicyQuota(kind, entityName string, limit int, existing map[string]string, policyName, document string) *Error {
	total := policySize(document)

	for name, doc := range existing {
		if name != policyName {
			total += policySize(doc)
		}
	}

	if total <= limit {
		return nil
	}

	return &Error{
		Code:    errLimitExceeded,
		Message: fmt.Sprintf("Maximum policy size of %d bytes exceeded for %s %s", limit, kind, entityName),
	}
}
