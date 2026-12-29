package iam

import (
	"encoding/json"
	"fmt"
)

// Default quotas of a managed policy and of a role trust policy, in characters
// without white space.
const (
	maxManagedPolicySize = 6144
	maxTrustPolicySize   = 2048
)

// The policy elements whose presence depends on the kind of policy.
const (
	elementAction       = "Action"
	elementNotAction    = "NotAction"
	elementResource     = "Resource"
	elementNotResource  = "NotResource"
	elementPrincipal    = "Principal"
	elementNotPrincipal = "NotPrincipal"
)

func malformedPolicy(message string) *Error {
	return &Error{Code: errMalformedPolicy, Message: message}
}

// validatePolicyDocument checks the document of an identity-based policy,
// managed or inline: its statements name resources and no principal.
func validatePolicyDocument(document string) *Error {
	return validatePolicy(document, identityStatementError)
}

// validateTrustPolicy checks the trust policy of a role, whose statements name
// principals and no resource, together with its size quota.
func validateTrustPolicy(document string) *Error {
	if err := validatePolicy(document, trustStatementError); err != nil {
		return err
	}

	return checkPolicySize("ACLSizePerRole", maxTrustPolicySize, document)
}

// validateManagedPolicy checks the document of a managed policy, together with
// its size quota.
func validateManagedPolicy(document string) *Error {
	if err := validatePolicyDocument(document); err != nil {
		return err
	}

	return checkPolicySize("PolicySize", maxManagedPolicySize, document)
}

func checkPolicySize(quota string, limit int, document string) *Error {
	if policySize(document) <= limit {
		return nil
	}

	return &Error{Code: errLimitExceeded, Message: fmt.Sprintf("Cannot exceed quota for %s: %d", quota, limit)}
}

// validatePolicy checks what the policy grammar requires of every document and
// runs check on each of its statements.
func validatePolicy(document string, check func(statement map[string]json.RawMessage) *Error) *Error {
	if document == "" {
		return missingParam("PolicyDocument")
	}

	var doc struct {
		Version   *string
		Statement json.RawMessage
	}

	if err := json.Unmarshal([]byte(document), &doc); err != nil || doc.Statement == nil {
		return malformedPolicy("Syntax errors in policy.")
	}

	if doc.Version != nil && *doc.Version != "2012-10-17" && *doc.Version != "2008-10-17" {
		return malformedPolicy("Syntax errors in policy.")
	}

	statements, ok := policyStatements(doc.Statement)
	if !ok {
		return malformedPolicy("Syntax errors in policy.")
	}

	for _, statement := range statements {
		if err := statementError(statement); err != nil {
			return err
		}

		if err := check(statement); err != nil {
			return err
		}
	}

	return nil
}

// policyStatements reads the Statement element, one object or a list of them.
func policyStatements(element json.RawMessage) ([]map[string]json.RawMessage, bool) {
	var list []map[string]json.RawMessage
	if err := json.Unmarshal(element, &list); err == nil {
		return list, list != nil
	}

	var one map[string]json.RawMessage
	if err := json.Unmarshal(element, &one); err != nil || one == nil {
		return nil, false
	}

	return []map[string]json.RawMessage{one}, true
}

// statementError checks what every statement needs.
func statementError(statement map[string]json.RawMessage) *Error {
	var effect string
	if err := json.Unmarshal(statement["Effect"], &effect); err != nil || (effect != "Allow" && effect != "Deny") {
		return malformedPolicy("Syntax errors in policy.")
	}

	if has(statement, elementAction) == has(statement, elementNotAction) {
		return malformedPolicy("Policy statement must contain actions.")
	}

	return nil
}

func identityStatementError(statement map[string]json.RawMessage) *Error {
	switch {
	case has(statement, elementPrincipal) || has(statement, elementNotPrincipal):
		return malformedPolicy("Policy document should not specify a principal.")
	case has(statement, elementResource) == has(statement, elementNotResource):
		return malformedPolicy("Policy statement must contain resources.")
	}

	return nil
}

func trustStatementError(statement map[string]json.RawMessage) *Error {
	switch {
	case has(statement, elementResource) || has(statement, elementNotResource):
		return malformedPolicy("Has prohibited field Resource.")
	case has(statement, elementPrincipal) == has(statement, elementNotPrincipal):
		return malformedPolicy("Missing required field Principal.")
	}

	return nil
}

func has(statement map[string]json.RawMessage, element string) bool {
	_, ok := statement[element]

	return ok
}
