package iam

import (
	"strings"
	"testing"
)

// TestValidatePolicyDocuments holds the policy grammar IAM applies to identity
// and trust policies.
func TestValidatePolicyDocuments(t *testing.T) {
	t.Parallel()

	const (
		allow     = `"Effect":"Allow","Action":"s3:GetObject"`
		resource  = `,"Resource":"*"`
		principal = `,"Principal":{"Service":"ec2.amazonaws.com"}`
	)

	document := func(statement string) string {
		return `{"Version":"2012-10-17","Statement":[{` + statement + `}]}`
	}

	tests := []struct {
		name     string
		document string
		identity bool
		trust    bool
	}{
		{name: "identity", document: document(allow + resource), identity: true},
		{name: "trust", document: document(allow + principal), trust: true},
		{name: "a single statement", document: `{"Statement":{` + allow + resource + `}}`, identity: true},
		{name: "no statements", document: `{"Statement":[]}`, identity: true, trust: true},
		{name: "negated elements", document: document(`"Effect":"Deny","NotAction":"s3:*","NotResource":"*"`), identity: true},
		{name: "resource and principal", document: document(allow + resource + principal)},
		{name: "neither resource nor principal", document: document(allow)},
		{name: "no action", document: document(`"Effect":"Allow"` + resource)},
		{name: "action and not action", document: document(allow + `,"NotAction":"s3:*"` + resource)},
		{name: "no effect", document: document(`"Action":"s3:GetObject"` + resource)},
		{name: "unknown effect", document: document(`"Effect":"allow","Action":"s3:GetObject"` + resource)},
		{name: "unknown version", document: `{"Version":"2020-01-01","Statement":[]}`},
		{name: "statement is a number", document: `{"Statement":1}`},
		{name: "statement is null", document: `{"Statement":null}`},
		{name: "not JSON", document: "not json"},
	}

	for _, tt := range tests {
		if got := validatePolicyDocument(tt.document) == nil; got != tt.identity {
			t.Errorf("%s: identity valid=%v, want %v", tt.name, got, tt.identity)
		}

		if got := validateTrustPolicy(tt.document) == nil; got != tt.trust {
			t.Errorf("%s: trust valid=%v, want %v", tt.name, got, tt.trust)
		}
	}
}

// TestValidatePolicyDocuments_SizeQuotas fills the quotas of a managed and a
// trust policy: white space does not count.
func TestValidatePolicyDocuments_SizeQuotas(t *testing.T) {
	t.Parallel()

	sized := func(element string, size int) string {
		prefix := `{"Statement":[{"Effect":"Allow","Action":"sts:AssumeRole",` + element + `:"`

		return prefix + strings.Repeat("a", size-len(prefix)-len(`"}]}`)) + `"}]}` + strings.Repeat(" ", 100)
	}

	for name, c := range map[string]struct {
		validate func(string) *Error
		element  string
		quota    int
	}{
		"managed": {validate: validateManagedPolicy, element: `"Resource"`, quota: 6144},
		"trust":   {validate: validateTrustPolicy, element: `"Principal"`, quota: 2048},
	} {
		if err := c.validate(sized(c.element, c.quota)); err != nil {
			t.Errorf("%s: at the quota: %v", name, err)
		}

		if err := c.validate(sized(c.element, c.quota+1)); err == nil || err.Code != errLimitExceeded {
			t.Errorf("%s: over the quota: %v", name, err)
		}
	}
}
