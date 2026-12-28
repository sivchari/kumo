package secretsmanager

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
)

const (
	errMalformedPolicy = "MalformedPolicyDocumentException"
	errPublicPolicy    = "PublicPolicyException"

	maxPolicyLength = 20480
)

var (
	// policyVersions are the policy language versions IAM accepts.
	policyVersions = []string{"2012-10-17", "2008-10-17"}
	// policyDocumentKeys are the members a policy document may have.
	policyDocumentKeys = []string{"Version", "Id", "Statement"}
	// policyStatementKeys are the members a statement may have.
	policyStatementKeys = []string{
		"Sid", "Effect", keyPrincipal, keyNotPrincipal, keyAction, keyNotAction, keyResource, keyNotResource, "Condition",
	}
)

// The values of a statement's Effect.
const (
	effectAllow = "Allow"
	effectDeny  = "Deny"
)

// Statement members that come in an allow/deny pair.
const (
	keyPrincipal    = "Principal"
	keyNotPrincipal = "NotPrincipal"
	keyAction       = "Action"
	keyNotAction    = "NotAction"
	keyResource     = "Resource"
	keyNotResource  = "NotResource"
)

// checkPolicySyntax validates the structure of a resource policy: valid JSON,
// a known Version, and statements that each carry an Effect, a principal, an
// action and a resource of the right JSON types. It returns the first problem
// found, or "" for a well-formed document.
//
// It does not check that action names exist, that resource ARNs belong to the
// secret, or the contents of Condition blocks.
func checkPolicySyntax(document string) string {
	var doc map[string]json.RawMessage
	if err := json.Unmarshal([]byte(document), &doc); err != nil {
		return "The resource policy is not a valid JSON object."
	}

	for key := range doc {
		if !slices.Contains(policyDocumentKeys, key) {
			return "The policy document has an unknown element: " + key + "."
		}
	}

	if raw, ok := doc["Version"]; ok {
		var version string
		if err := json.Unmarshal(raw, &version); err != nil || !slices.Contains(policyVersions, version) {
			return "The policy Version must be 2012-10-17 or 2008-10-17."
		}
	}

	statements, msg := policyStatements(doc["Statement"])
	if msg != "" {
		return msg
	}

	for _, stmt := range statements {
		if msg := checkPolicyStatement(stmt); msg != "" {
			return msg
		}
	}

	return ""
}

// policyStatements decodes the Statement element, a statement object or a
// non-empty array of them.
func policyStatements(raw json.RawMessage) ([]map[string]json.RawMessage, string) {
	if len(raw) == 0 {
		return nil, "The policy document must have a Statement element."
	}

	var list []map[string]json.RawMessage
	if err := json.Unmarshal(raw, &list); err != nil {
		var single map[string]json.RawMessage
		if err := json.Unmarshal(raw, &single); err != nil {
			return nil, "The policy Statement must be an object or an array of objects."
		}

		list = []map[string]json.RawMessage{single}
	}

	if len(list) == 0 {
		return nil, "The policy Statement must not be empty."
	}

	return list, ""
}

// checkPolicyStatement validates one statement of a resource policy.
func checkPolicyStatement(stmt map[string]json.RawMessage) string {
	for key := range stmt {
		if !slices.Contains(policyStatementKeys, key) {
			return "The policy statement has an unknown element: " + key + "."
		}
	}

	if !isEffect(stmt["Effect"]) {
		return "The policy statement Effect must be Allow or Deny."
	}

	if stmt[keyResource] == nil && stmt[keyNotResource] == nil {
		return "A required element is missing from the policy."
	}

	for _, group := range [][2]string{
		{keyPrincipal, keyNotPrincipal},
		{keyAction, keyNotAction},
		{keyResource, keyNotResource},
	} {
		if !hasExactlyOne(stmt, group[0], group[1]) {
			return "The policy statement must have exactly one of " + group[0] + " or " + group[1] + "."
		}
	}

	for _, key := range []string{keyAction, keyNotAction, keyResource, keyNotResource} {
		if raw, ok := stmt[key]; ok && !isStringOrStringList(raw) {
			return "The policy statement " + key + " must be a string or an array of strings."
		}
	}

	if raw, ok := stmt[keyAction]; ok && !onlySecretsManagerActions(raw) {
		return "The Action element can contain only * or secretsmanager actions."
	}

	if raw, ok := stmt["Condition"]; ok {
		var condition map[string]json.RawMessage
		if err := json.Unmarshal(raw, &condition); err != nil {
			return "The policy statement Condition must be an object."
		}
	}

	return ""
}

// isEffect reports whether raw is Allow or Deny in any case: AWS takes
// "allow", though IAM documents Effect as case sensitive.
func isEffect(raw json.RawMessage) bool {
	var effect string

	return json.Unmarshal(raw, &effect) == nil &&
		(strings.EqualFold(effect, effectAllow) || strings.EqualFold(effect, effectDeny))
}

// onlySecretsManagerActions reports whether every action of an Action element,
// a string or a list of strings, is * or one of Secrets Manager.
func onlySecretsManagerActions(raw json.RawMessage) bool {
	var actions []string
	if err := json.Unmarshal(raw, &actions); err != nil {
		var single string
		if err := json.Unmarshal(raw, &single); err != nil {
			return false
		}

		actions = []string{single}
	}

	return !slices.ContainsFunc(actions, func(action string) bool {
		service, _, found := strings.Cut(action, ":")

		return action != "*" && (!found || !strings.EqualFold(service, "secretsmanager"))
	})
}

// hasExactlyOne reports whether exactly one of the two members is present.
func hasExactlyOne(stmt map[string]json.RawMessage, a, b string) bool {
	_, hasA := stmt[a]
	_, hasB := stmt[b]

	return hasA != hasB
}

// isStringOrStringList reports whether raw is a non-empty string or a
// non-empty array of non-empty strings.
func isStringOrStringList(raw json.RawMessage) bool {
	var single string
	if err := json.Unmarshal(raw, &single); err == nil {
		return single != ""
	}

	var list []string
	if err := json.Unmarshal(raw, &list); err != nil || len(list) == 0 {
		return false
	}

	return !slices.Contains(list, "")
}

// grantsBroadAccess reports whether a well-formed policy certainly grants broad
// access: an Allow statement has a wildcard principal and no Condition, and no
// Deny statement could take that access away from the public.
//
// AWS decides this with the Zelkova reasoning engine. Policies whose verdict
// depends on evaluating Condition blocks, or a Deny that uses a wildcard
// principal or NotPrincipal, are let through rather than guessed at. A Deny that
// names its principals leaves everyone else in, so it does not count.
func grantsBroadAccess(document string) bool {
	var doc map[string]json.RawMessage
	if err := json.Unmarshal([]byte(document), &doc); err != nil {
		return false
	}

	statements, _ := policyStatements(doc["Statement"])
	broad := false

	for _, stmt := range statements {
		var effect string
		if err := json.Unmarshal(stmt["Effect"], &effect); err != nil {
			return false
		}

		wildcard := isWildcardPrincipal(stmt[keyPrincipal])

		if strings.EqualFold(effect, effectDeny) {
			if wildcard || stmt["NotPrincipal"] != nil {
				return false
			}

			continue
		}

		if wildcard && !hasCondition(stmt["Condition"]) {
			broad = true
		}
	}

	return broad
}

// isWildcardPrincipal reports whether a Principal element is "*" or names "*"
// as an AWS principal.
func isWildcardPrincipal(raw json.RawMessage) bool {
	var principal string
	if err := json.Unmarshal(raw, &principal); err == nil {
		return principal == "*"
	}

	var principals map[string]json.RawMessage
	if err := json.Unmarshal(raw, &principals); err != nil {
		return false
	}

	var single string
	if err := json.Unmarshal(principals["AWS"], &single); err == nil {
		return single == "*"
	}

	var list []string

	return json.Unmarshal(principals["AWS"], &list) == nil && slices.Contains(list, "*")
}

// hasCondition reports whether a Condition element restricts the statement.
func hasCondition(raw json.RawMessage) bool {
	var condition map[string]json.RawMessage

	return json.Unmarshal(raw, &condition) == nil && len(condition) > 0
}

// validPolicyLength answers with InvalidParameterException when a resource
// policy is empty or longer than the documented limit.
func validPolicyLength(w http.ResponseWriter, policy string) bool {
	if policy == "" || longerThan(policy, maxPolicyLength) {
		writeSecretsManagerError(w, errInvalidParameter,
			"ResourcePolicy must be between 1 and 20480 characters.", http.StatusBadRequest)

		return false
	}

	return true
}

// ValidateResourcePolicy handles the ValidateResourcePolicy action.
//
// It checks the policy syntax only. The broad-access analysis AWS performs with
// Zelkova and the check that the policy does not lock out the caller are not
// emulated, so a well-formed policy always passes.
func (s *Service) ValidateResourcePolicy(w http.ResponseWriter, r *http.Request) {
	var req ValidateResourcePolicyRequest
	if !decodeRequest(w, r, &req) {
		return
	}

	if !validPolicyLength(w, req.ResourcePolicy) {
		return
	}

	if req.SecretID != "" {
		if !requireSecretID(w, req.SecretID) {
			return
		}

		if _, err := s.storage.DescribeSecret(r.Context(), req.SecretID); err != nil {
			writeStorageError(w, err)

			return
		}
	}

	if msg := checkPolicySyntax(req.ResourcePolicy); msg != "" {
		writeSecretsManagerError(w, errMalformedPolicy, msg, http.StatusBadRequest)

		return
	}

	writeJSONResponse(w, ValidateResourcePolicyResponse{
		PolicyValidationPassed: true,
		ValidationErrors:       []ValidationErrorsEntry{},
	})
}
