package secretsmanager

import "testing"

func TestGrantsBroadAccess(t *testing.T) {
	t.Parallel()

	const (
		allowAll  = `{"Effect":"Allow","Principal":"*","Action":"secretsmanager:GetSecretValue","Resource":"*"}`
		denyOther = `{"Effect":"Deny","Principal":"*","Action":"*","Resource":"*","Condition":{"StringNotEquals":{"aws:PrincipalOrgID":"o-1"}}}`
	)

	tests := []struct {
		name     string
		document string
		want     bool
	}{
		{name: "wildcard principal", document: `{"Statement":[` + allowAll + `]}`, want: true},
		{name: "single statement object", document: `{"Statement":` + allowAll + `}`, want: true},
		{name: "wildcard AWS principal", document: `{"Statement":[{"Effect":"Allow","Principal":{"AWS":"*"},"Action":"*","Resource":"*"}]}`, want: true},
		{name: "wildcard in AWS principal list", document: `{"Statement":[{"Effect":"Allow","Principal":{"AWS":["arn:aws:iam::123456789012:root","*"]},"Action":"*","Resource":"*"}]}`, want: true},
		{name: "empty Condition", document: `{"Statement":[{"Effect":"Allow","Principal":"*","Action":"*","Resource":"*","Condition":{}}]}`, want: true},
		{name: "account principal", document: `{"Statement":[{"Effect":"Allow","Principal":{"AWS":"arn:aws:iam::123456789012:root"},"Action":"*","Resource":"*"}]}`},
		{name: "service principal", document: `{"Statement":[{"Effect":"Allow","Principal":{"Service":"s3.amazonaws.com"},"Action":"*","Resource":"*"}]}`},
		{name: "Condition may narrow it", document: `{"Statement":[{"Effect":"Allow","Principal":"*","Action":"*","Resource":"*","Condition":{"StringEquals":{"aws:SourceVpc":"vpc-1"}}}]}`},
		{name: "Deny may narrow it", document: `{"Statement":[` + allowAll + `,` + denyOther + `]}`},
		{name: "Deny only", document: `{"Statement":[` + denyOther + `]}`},
		{name: "wildcard Deny without Condition", document: `{"Statement":[` + allowAll + `,{"Effect":"Deny","Principal":{"AWS":"*"},"Action":"*","Resource":"*"}]}`},
		{name: "Deny with NotPrincipal", document: `{"Statement":[` + allowAll + `,{"Effect":"Deny","NotPrincipal":{"AWS":"arn:aws:iam::123456789012:root"},"Action":"*","Resource":"*"}]}`},
		{name: "Deny of a named principal", document: `{"Statement":[{"Effect":"Deny","Principal":{"AWS":"arn:aws:iam::123456789012:root"},"Action":"*","Resource":"*"},` + allowAll + `]}`, want: true},
		{name: "lower-case allow", document: `{"Statement":[{"Effect":"allow","Principal":"*","Action":"*","Resource":"*"}]}`, want: true},
		{name: "lower-case deny", document: `{"Statement":[` + allowAll + `,{"Effect":"deny","Principal":"*","Action":"*","Resource":"*"}]}`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := grantsBroadAccess(tt.document); got != tt.want {
				t.Errorf("grantsBroadAccess(%s) = %v, want %v", tt.document, got, tt.want)
			}
		})
	}
}

// The accepted documents are the statements CDK adds for denyAccountRootDelete
// and a cross-account grantRead, and documents as Terraform writes them.
func TestCheckPolicySyntax_Accepted(t *testing.T) {
	t.Parallel()

	for _, document := range []string{
		`{"Version":"2012-10-17","Statement":[` +
			`{"Effect":"Deny","Principal":{"AWS":"arn:aws:iam::123456789012:root"},"Action":"secretsmanager:DeleteSecret","Resource":"*"},` +
			`{"Effect":"Allow","Principal":{"AWS":"arn:aws:iam::210987654321:root"},` +
			`"Action":["secretsmanager:GetSecretValue","secretsmanager:DescribeSecret"],"Resource":"*",` +
			`"Condition":{"ForAnyValue:StringEquals":{"secretsmanager:VersionStage":"AWSCURRENT"}}}]}`,
		`{"Version":"2012-10-17","Statement":[{"Sid":"","Effect":"Allow",` +
			`"Action":"secretsmanager:*","Resource":"*","Principal":{"AWS":["arn:aws:iam::123456789012:role/app"]}}]}`,
		`{"Statement":{"Effect":"deny","Principal":"*","Action":["SecretsManager:GetSecretValue","secretsmanager:Describe*","*"],"Resource":"*"}}`,
		`{"Statement":[{"Effect":"allow","Principal":"*","NotAction":"s3:*","Resource":"*","Condition":{"StringEquals":{"aws:PrincipalOrgID":"o-1"}}}]}`,
	} {
		if got := checkPolicySyntax(document); got != "" {
			t.Errorf("checkPolicySyntax(%s) = %q, want none", document, got)
		}
	}
}

func TestCheckPolicySyntax_Refused(t *testing.T) {
	t.Parallel()

	// The two messages are what AWS answers.
	const (
		otherAction = "The Action element can contain only * or secretsmanager actions."
		missing     = "A required element is missing from the policy."
	)

	statement := func(members string) string {
		return `{"Statement":[{` + members + `}]}`
	}

	tests := []struct {
		name     string
		document string
		want     string // any message when empty
	}{
		{name: "another service", document: statement(`"Effect":"Allow","Principal":"*","Action":"s3:GetObject","Resource":"*"`), want: otherAction},
		{name: "another service in a list", document: statement(`"Effect":"Allow","Principal":"*","Action":["secretsmanager:GetSecretValue","kms:Decrypt"],"Resource":"*"`), want: otherAction},
		{name: "a service without an action", document: statement(`"Effect":"Deny","Principal":"*","Action":"secretsmanager","Resource":"*"`), want: otherAction},
		{name: "missing Resource", document: statement(`"Effect":"Allow","Principal":"*","Action":"*"`), want: missing},
		{name: "not json", document: `{`},
		{name: "not an object", document: `[]`},
		{name: "unknown top-level element", document: `{"Foo":1,"Statement":[{"Effect":"Allow","Principal":"*","Action":"*","Resource":"*"}]}`},
		{name: "bad version", document: `{"Version":"2020-01-01","Statement":[{"Effect":"Allow","Principal":"*","Action":"*","Resource":"*"}]}`},
		{name: "missing Statement", document: `{"Version":"2012-10-17"}`},
		{name: "empty Statement", document: `{"Statement":[]}`},
		{name: "Statement of the wrong type", document: `{"Statement":"x"}`},
		{name: "bad Effect", document: statement(`"Effect":"Maybe","Principal":"*","Action":"*","Resource":"*"`)},
		{name: "missing Effect", document: statement(`"Principal":"*","Action":"*","Resource":"*"`)},
		{name: "missing Principal", document: statement(`"Effect":"Allow","Action":"*","Resource":"*"`)},
		{name: "Principal and NotPrincipal", document: statement(`"Effect":"Allow","Principal":"*","NotPrincipal":"*","Action":"*","Resource":"*"`)},
		{name: "missing Action", document: statement(`"Effect":"Allow","Principal":"*","Resource":"*"`)},
		{name: "Action of the wrong type", document: statement(`"Effect":"Allow","Principal":"*","Action":1,"Resource":"*"`)},
		{name: "empty Action list", document: statement(`"Effect":"Allow","Principal":"*","Action":[],"Resource":"*"`)},
		{name: "Condition of the wrong type", document: statement(`"Effect":"Allow","Principal":"*","Action":"*","Resource":"*","Condition":"x"`)},
		{name: "unknown statement element", document: statement(`"Effect":"Allow","Principal":"*","Action":"*","Resource":"*","Foo":1`)},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := checkPolicySyntax(tt.document)
			if got == "" || tt.want != "" && got != tt.want {
				t.Errorf("checkPolicySyntax(%s) = %q, want %q", tt.document, got, tt.want)
			}
		})
	}
}
