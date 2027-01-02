package kms

import (
	"encoding/json"
	"fmt"
	"regexp"
)

// maxPolicyBytes is the largest key policy KMS stores.
const maxPolicyBytes = 32768

// policyCharacters is the pattern of the Policy member in the AWS KMS API
// reference.
var policyCharacters = regexp.MustCompile(`^[\x{0009}\x{000A}\x{000D}\x{0020}-\x{00FF}]+$`)

// checkPolicyDocument rejects what KMS would not store as a key policy. It
// checks the grammar only, not what the statements allow, and kumo does not
// enforce them.
func checkPolicyDocument(policy string) error {
	if len(policy) > maxPolicyBytes {
		return &ServiceError{Code: errLimitExceeded, Message: fmt.Sprintf("The key policy exceeds %d bytes.", maxPolicyBytes)}
	}

	if !policyCharacters.MatchString(policy) {
		return &ServiceError{Code: errValidation, Message: "1 validation error detected: Value at 'policy' failed to satisfy constraint: Member must satisfy regular expression pattern: [\\u0009\\u000A\\u000D\\u0020-\\u00FF]+"}
	}

	var document map[string]any
	if err := json.Unmarshal([]byte(policy), &document); err != nil {
		return malformedPolicy("The policy is not a JSON object.")
	}

	if version, ok := document["Version"]; ok && version != "2012-10-17" && version != "2008-10-17" {
		return malformedPolicy("The policy has an invalid Version.")
	}

	statements, ok := document["Statement"].([]any)
	if !ok && document["Statement"] != nil {
		statements = []any{document["Statement"]}
	}

	if len(statements) == 0 {
		return malformedPolicy("The policy has no statement.")
	}

	for _, statement := range statements {
		if err := checkPolicyStatement(statement); err != nil {
			return err
		}
	}

	return nil
}

// checkPolicyStatement rejects a statement a key policy cannot hold.
func checkPolicyStatement(value any) error {
	statement, ok := value.(map[string]any)

	switch {
	case !ok:
		return malformedPolicy("The policy has a statement that is not a JSON object.")
	case statement["Effect"] != "Allow" && statement["Effect"] != "Deny":
		return malformedPolicy("The Effect of a statement must be Allow or Deny.")
	case !namesPrincipal(statement["Principal"]) && !namesPrincipal(statement["NotPrincipal"]):
		return malformedPolicy("Every statement of a key policy needs a principal.")
	default:
		return nil
	}
}

// namesPrincipal reports whether a Principal element names anyone.
func namesPrincipal(element any) bool {
	switch principal := element.(type) {
	case string:
		return principal != ""
	case map[string]any:
		return len(principal) > 0
	default:
		return false
	}
}

// malformedPolicy is the refusal of a policy whose grammar is wrong.
func malformedPolicy(message string) error {
	return &ServiceError{Code: errMalformedPolicy, Message: message}
}
