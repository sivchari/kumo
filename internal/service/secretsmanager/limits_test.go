package secretsmanager

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Request members and actions the limit tests send.
const (
	actionCreateSecret      = "CreateSecret"
	actionPutSecretValue    = "PutSecretValue"
	actionUpdateSecret      = "UpdateSecret"
	actionUpdateStage       = "UpdateSecretVersionStage"
	actionPutPolicy         = "PutResourcePolicy"
	actionGetRandomPassword = "GetRandomPassword"

	memberName         = "Name"
	memberSecretID     = "SecretId"
	memberSecretString = "SecretString"
	memberDescription  = "Description"
	memberKmsKeyID     = "KmsKeyId"
	memberStages       = "VersionStages"
	memberStage        = "VersionStage"
	memberPolicy       = "ResourcePolicy"
	memberLength       = "PasswordLength"
	memberExclude      = "ExcludeCharacters"

	// wide is a character of two bytes.
	wide      = "é"
	nextValue = "second"
)

// body is a JSON request body.
type body map[string]any

// limitCase is a request sent to a service holding one secret.
type limitCase struct {
	name   string
	action string
	req    body
}

// call sends a request to the service and returns the response.
func call(t *testing.T, svc *Service, action string, req body) *httptest.ResponseRecorder {
	t.Helper()

	data, err := json.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}

	r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", strings.NewReader(string(data)))
	r.Header.Set("X-Amz-Target", "secretsmanager."+action)

	w := httptest.NewRecorder()
	svc.DispatchAction(w, r)

	return w
}

// runLimitCases sends each request to a new service and checks the error code
// of the response, or that it succeeds when code is empty.
func runLimitCases(t *testing.T, code string, cases []limitCase) {
	t.Helper()

	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			store := NewMemoryStorage("")
			newTestSecret(t, store)

			w := call(t, New(store, ""), tt.action, tt.req)

			if code != "" {
				assertErrorCode(t, w, code)
			} else if w.Code != http.StatusOK {
				t.Errorf("response = %d %s, want 200", w.Code, w.Body.String())
			}
		})
	}
}

// paddedPolicy returns a well-formed resource policy of length characters,
// most of them two bytes long.
func paddedPolicy(length int) string {
	const (
		head = `{"Statement":{"Effect":"Deny","Principal":"*","Action":"*","Resource":"*","Sid":"`
		tail = `"}}`
	)

	return head + strings.Repeat(wide, length-len(head)-len(tail)) + tail
}

func TestLimits_AcceptedAtTheLimit(t *testing.T) {
	t.Parallel()

	label := strings.Repeat(wide, 256)

	runLimitCases(t, "", []limitCase{
		{"staging label", actionPutSecretValue, body{memberSecretID: testName, memberSecretString: nextValue, memberStages: []string{label}}},
		{"moved staging label", actionUpdateStage, body{memberSecretID: testName, memberStage: label, "MoveToVersionId": tokenV1}},
		{"resource policy", actionPutPolicy, body{memberSecretID: testName, memberPolicy: paddedPolicy(maxPolicyLength)}},
		{"description", actionCreateSecret, body{memberName: nameNoValue, memberDescription: strings.Repeat(wide, 2048)}},
		{"string value", actionCreateSecret, body{memberName: nameNoValue, memberSecretString: strings.Repeat(wide, 65536)}},
		{"name", actionCreateSecret, body{memberName: strings.Repeat("n", 512)}},
		{"name of every kind of character", actionCreateSecret, body{memberName: "Az09/_+=.@!-"}},
		{"one-character password", actionGetRandomPassword, body{memberLength: 1}},
	})
}

func TestLimits_Refused(t *testing.T) {
	t.Parallel()

	label := strings.Repeat(wide, 257)
	description := strings.Repeat("d", 2049)
	kmsKeyID := strings.Repeat("k", 2049)
	value := strings.Repeat("v", 65537)

	runLimitCases(t, errInvalidParameter, []limitCase{
		{"staging label", actionPutSecretValue, body{memberSecretID: testName, memberSecretString: nextValue, memberStages: []string{label}}},
		{"moved staging label", actionUpdateStage, body{memberSecretID: testName, memberStage: label, "MoveToVersionId": tokenV1}},
		{"resource policy", actionPutPolicy, body{memberSecretID: testName, memberPolicy: paddedPolicy(maxPolicyLength + 1)}},
		{"description", actionCreateSecret, body{memberName: nameNoValue, memberDescription: description}},
		{"updated description", actionUpdateSecret, body{memberSecretID: testName, memberDescription: description}},
		{"KMS key ID", actionCreateSecret, body{memberName: nameNoValue, memberKmsKeyID: kmsKeyID}},
		{"updated KMS key ID", actionUpdateSecret, body{memberSecretID: testName, memberKmsKeyID: kmsKeyID}},
		{"replica KMS key ID", "ReplicateSecretToRegions", body{
			memberSecretID: testName, "AddReplicaRegions": []ReplicaRegion{{Region: "eu-west-1", KmsKeyID: kmsKeyID}},
		}},
		{"string value", actionCreateSecret, body{memberName: nameNoValue, memberSecretString: value}},
		{"put binary value", actionPutSecretValue, body{memberSecretID: testName, "SecretBinary": make([]byte, 65537)}},
		{"updated string value", actionUpdateSecret, body{memberSecretID: testName, memberSecretString: value}},
		{"name too long", actionCreateSecret, body{memberName: strings.Repeat("n", 513)}},
		{"name with a space", actionCreateSecret, body{memberName: "my secret"}},
		{"name with a colon", actionCreateSecret, body{memberName: "a:b"}},
		{"name beyond ASCII", actionCreateSecret, body{memberName: wide}},
		{"excluded characters", actionGetRandomPassword, body{memberExclude: strings.Repeat("x", 4097)}},
		{"password length of zero", actionGetRandomPassword, body{memberLength: 0}},
	})
}
