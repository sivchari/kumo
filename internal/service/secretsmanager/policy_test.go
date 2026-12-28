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

// The messages and the accepted lower-case Effect are what AWS answers.
func TestCheckPolicySyntax_AsAWS(t *testing.T) {
	t.Parallel()

	const (
		otherAction = "The Action element can contain only * or secretsmanager actions."
		missing     = "A required element is missing from the policy."
	)

	statement := func(effect, action, resource string) string {
		return `{"Statement":[{"Effect":"` + effect + `","Principal":"*","Action":` + action + resource + `}]}`
	}

	tests := []struct {
		document, want string
	}{
		{statement("Allow", `"s3:GetObject"`, `,"Resource":"*"`), otherAction},
		{statement("Allow", `["secretsmanager:GetSecretValue","kms:Decrypt"]`, `,"Resource":"*"`), otherAction},
		{statement("Deny", `"secretsmanager"`, `,"Resource":"*"`), otherAction},
		{statement("Allow", `["SecretsManager:GetSecretValue","secretsmanager:Describe*","*"]`, `,"Resource":"*"`), ""},
		{statement("Allow", `"secretsmanager:GetSecretValue"`, ``), missing},
		{statement("allow", `"secretsmanager:GetSecretValue"`, `,"Resource":"*"`), ""},
		{statement("deny", `"*"`, `,"Resource":"*"`), ""},
	}

	for _, tt := range tests {
		if got := checkPolicySyntax(tt.document); got != tt.want {
			t.Errorf("checkPolicySyntax(%s) = %q, want %q", tt.document, got, tt.want)
		}
	}
}

// The statements CDK adds for denyAccountRootDelete and a cross-account
// grantRead, and a document as Terraform's aws_iam_policy_document writes it.
func TestCheckPolicySyntax_ToolDocuments(t *testing.T) {
	t.Parallel()

	for _, document := range []string{
		`{"Version":"2012-10-17","Statement":[` +
			`{"Effect":"Deny","Principal":{"AWS":"arn:aws:iam::123456789012:root"},"Action":"secretsmanager:DeleteSecret","Resource":"*"},` +
			`{"Effect":"Allow","Principal":{"AWS":"arn:aws:iam::210987654321:root"},` +
			`"Action":["secretsmanager:GetSecretValue","secretsmanager:DescribeSecret"],"Resource":"*",` +
			`"Condition":{"ForAnyValue:StringEquals":{"secretsmanager:VersionStage":"AWSCURRENT"}}}]}`,
		`{"Version":"2012-10-17","Statement":[{"Sid":"","Effect":"Allow",` +
			`"Action":"secretsmanager:*","Resource":"*","Principal":{"AWS":["arn:aws:iam::123456789012:role/app"]}}]}`,
	} {
		if got := checkPolicySyntax(document); got != "" {
			t.Errorf("checkPolicySyntax(%s) = %q, want none", document, got)
		}
	}
}

func TestCheckPolicySyntax(t *testing.T) {
	t.Parallel()

	const valid = `{"Version":"2012-10-17","Statement":[{"Effect":"Allow","Principal":{"AWS":"arn:aws:iam::123456789012:root"},"Action":"secretsmanager:GetSecretValue","Resource":"*"}]}`

	tests := []struct {
		name     string
		document string
		wantErr  bool
	}{
		{name: "valid", document: valid},
		{name: "single statement object", document: `{"Statement":{"Effect":"Deny","Principal":"*","Action":["secretsmanager:*"],"Resource":"*"}}`},
		{name: "NotAction with Condition", document: `{"Statement":[{"Effect":"Allow","Principal":"*","NotAction":"s3:*","Resource":"*","Condition":{"StringEquals":{"aws:PrincipalOrgID":"o-1"}}}]}`},
		{name: "not json", document: `{`, wantErr: true},
		{name: "not an object", document: `[]`, wantErr: true},
		{name: "unknown top-level element", document: `{"Statement":[],"Foo":1}`, wantErr: true},
		{name: "bad version", document: `{"Version":"2020-01-01","Statement":[{"Effect":"Allow","Principal":"*","Action":"*","Resource":"*"}]}`, wantErr: true},
		{name: "missing Statement", document: `{"Version":"2012-10-17"}`, wantErr: true},
		{name: "empty Statement", document: `{"Statement":[]}`, wantErr: true},
		{name: "Statement of the wrong type", document: `{"Statement":"x"}`, wantErr: true},
		{name: "bad Effect", document: `{"Statement":[{"Effect":"Maybe","Principal":"*","Action":"*","Resource":"*"}]}`, wantErr: true},
		{name: "missing Effect", document: `{"Statement":[{"Principal":"*","Action":"*","Resource":"*"}]}`, wantErr: true},
		{name: "missing Principal", document: `{"Statement":[{"Effect":"Allow","Action":"*","Resource":"*"}]}`, wantErr: true},
		{name: "Principal and NotPrincipal", document: `{"Statement":[{"Effect":"Allow","Principal":"*","NotPrincipal":"*","Action":"*","Resource":"*"}]}`, wantErr: true},
		{name: "missing Action", document: `{"Statement":[{"Effect":"Allow","Principal":"*","Resource":"*"}]}`, wantErr: true},
		{name: "missing Resource", document: `{"Statement":[{"Effect":"Allow","Principal":"*","Action":"*"}]}`, wantErr: true},
		{name: "Action of the wrong type", document: `{"Statement":[{"Effect":"Allow","Principal":"*","Action":1,"Resource":"*"}]}`, wantErr: true},
		{name: "empty Action list", document: `{"Statement":[{"Effect":"Allow","Principal":"*","Action":[],"Resource":"*"}]}`, wantErr: true},
		{name: "Condition of the wrong type", document: `{"Statement":[{"Effect":"Allow","Principal":"*","Action":"*","Resource":"*","Condition":"x"}]}`, wantErr: true},
		{name: "unknown statement element", document: `{"Statement":[{"Effect":"Allow","Principal":"*","Action":"*","Resource":"*","Foo":1}]}`, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if msg := checkPolicySyntax(tt.document); (msg != "") != tt.wantErr {
				t.Errorf("checkPolicySyntax(%s) = %q, wantErr %v", tt.document, msg, tt.wantErr)
			}
		})
	}
}
