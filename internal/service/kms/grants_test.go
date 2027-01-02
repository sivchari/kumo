package kms

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const (
	testGranteeARN       = "arn:aws:iam::000000000000:role/grantee"
	testServicePrincipal = "ec2.amazonaws.com"
	testRetiringARN      = "arn:aws:iam::000000000000:user/retirer"
	testSourceARN        = "arn:aws:ec2:us-east-1:000000000000:instance/i-1"
)

func newGrantTestKey(t *testing.T, storage *MemoryStorage) *Key {
	t.Helper()

	key, err := storage.CreateKey(t.Context(), &CreateKeyRequest{})
	if err != nil {
		t.Fatalf("CreateKey: %v", err)
	}

	return key
}

func TestCreateGrant_LimitExceeded(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	storage := NewMemoryStorage()
	key := newGrantTestKey(t, storage)

	// Filled in place: storage hands out copies.
	stored := storage.Keys[key.KeyID]
	for range maxGrantsPerKey {
		stored.Grants = append(stored.Grants, &Grant{GrantID: "filler", KeyID: key.KeyID})
	}

	_, _, err := storage.CreateGrant(ctx, key.KeyID, &CreateGrantParams{GranteePrincipal: testGranteeARN, Operations: []string{opEncrypt}})
	assertServiceErrorCode(t, err, errLimitExceeded)
}

func ptr[T any](v T) *T { return &v }

// The AWS SDK of the integration tests has no service principal members, so
// these rules are checked over HTTP.
func TestGrantAPI_RejectsInvalidMemberCombinations(t *testing.T) {
	t.Parallel()

	svc := New(NewMemoryStorage())
	keyID := createKeyViaAPI(t, svc)
	operations := []string{opEncrypt}
	source := &GrantConstraints{SourceArn: testSourceARN}

	cases := []struct {
		name   string
		action string
		req    any
	}{
		{"both grantees", opCreateGrant, CreateGrantRequest{KeyID: keyID, GranteePrincipal: ptr(testGranteeARN), GranteeServicePrincipal: ptr(testServicePrincipal), RetiringPrincipal: ptr(testRetiringARN), Constraints: source, Operations: operations}},
		{"no grantee", opCreateGrant, CreateGrantRequest{KeyID: keyID, Operations: operations}},
		{"service grantee without SourceArn", opCreateGrant, CreateGrantRequest{KeyID: keyID, GranteeServicePrincipal: ptr(testServicePrincipal), RetiringPrincipal: ptr(testRetiringARN), Operations: operations}},
		{"service grantee without a retiring principal", opCreateGrant, CreateGrantRequest{KeyID: keyID, GranteeServicePrincipal: ptr(testServicePrincipal), Constraints: source, Operations: operations}},
		{"both retiring principals", opCreateGrant, CreateGrantRequest{KeyID: keyID, GranteePrincipal: ptr(testGranteeARN), RetiringPrincipal: ptr(testRetiringARN), RetiringServicePrincipal: ptr(testServicePrincipal), Operations: operations}},
		{"service principal pattern", opCreateGrant, CreateGrantRequest{KeyID: keyID, GranteeServicePrincipal: ptr("not a service"), RetiringPrincipal: ptr(testRetiringARN), Constraints: source, Operations: operations}},
		{"operations missing", opCreateGrant, CreateGrantRequest{KeyID: keyID, GranteePrincipal: ptr(testGranteeARN)}},
		{"list both grantees", "ListGrants", ListGrantsRequest{KeyID: keyID, GranteePrincipal: ptr(testGranteeARN), GranteeServicePrincipal: ptr(testServicePrincipal)}},
		{"retirable without a principal", "ListRetirableGrants", ListRetirableGrantsRequest{}},
		{"retirable with both principals", "ListRetirableGrants", ListRetirableGrantsRequest{RetiringPrincipal: ptr(testRetiringARN), RetiringServicePrincipal: ptr(testServicePrincipal)}},
	}

	for _, tc := range cases {
		rec := callKMS(t, svc, tc.action, tc.req)
		if got := errorCodeOf(t, rec); got != errValidation {
			t.Errorf("%s: error code = %q (status %d), want %q", tc.name, got, rec.Code, errValidation)
		}
	}
}

func TestGrantAPI_ServicePrincipals(t *testing.T) {
	t.Parallel()

	svc := New(NewMemoryStorage())
	keyID := createKeyViaAPI(t, svc)

	for _, req := range []CreateGrantRequest{
		{
			GranteeServicePrincipal: ptr(testServicePrincipal),
			RetiringPrincipal:       ptr(testRetiringARN),
			Constraints:             &GrantConstraints{SourceArn: testSourceARN},
		},
		{GranteePrincipal: ptr(testGranteeARN), RetiringServicePrincipal: ptr(testServicePrincipal)},
	} {
		req.KeyID, req.Operations = keyID, []string{opEncrypt}

		if rec := callKMS(t, svc, opCreateGrant, req); rec.Code != http.StatusOK {
			t.Fatalf("CreateGrant: status %d, body %s", rec.Code, rec.Body)
		}
	}

	entry := listOneGrant(t, svc, "ListGrants", ListGrantsRequest{KeyID: keyID, GranteeServicePrincipal: ptr(testServicePrincipal)})
	if entry.GranteePrincipal != testServicePrincipal || entry.GranteeServicePrincipal != testServicePrincipal || entry.Constraints.SourceArn != testSourceARN {
		t.Errorf("entry = %+v, want the service principal reported as grantee with its SourceArn", entry)
	}

	entry = listOneGrant(t, svc, "ListRetirableGrants", ListRetirableGrantsRequest{RetiringServicePrincipal: ptr(testServicePrincipal)})
	if entry.RetiringServicePrincipal != testServicePrincipal || entry.GranteePrincipal != testGranteeARN {
		t.Errorf("retirable entry = %+v, want the grant %s retires", entry, testServicePrincipal)
	}
}

// listOneGrant calls a grant listing and returns its only entry.
func listOneGrant(t *testing.T, svc *Service, action string, req any) GrantListEntry {
	t.Helper()

	rec := callKMS(t, svc, action, req)

	var listed ListGrantsResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &listed); err != nil {
		t.Fatalf("decode %s: %v", action, err)
	}

	if len(listed.Grants) != 1 || listed.GrantCount != 1 {
		t.Fatalf("%s = %s, want one grant", action, rec.Body)
	}

	return listed.Grants[0]
}

func createKeyViaAPI(t *testing.T, svc *Service) string {
	t.Helper()

	rec := callKMS(t, svc, "CreateKey", map[string]any{})

	var out CreateKeyResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || out.KeyMetadata == nil {
		t.Fatalf("CreateKey: status %d, body %s, err %v", rec.Code, rec.Body, err)
	}

	return out.KeyMetadata.KeyID
}

func callKMS(t *testing.T, svc *Service, action string, body any) *httptest.ResponseRecorder {
	t.Helper()

	payload, err := json.Marshal(body)
	if err != nil {
		t.Fatalf("marshal %s: %v", action, err)
	}

	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", strings.NewReader(string(payload)))
	req.Header.Set("X-Amz-Target", "TrentService."+action)

	rec := httptest.NewRecorder()
	svc.DispatchAction(rec, req)

	return rec
}

func errorCodeOf(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()

	var body map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode error body %s: %v", rec.Body, err)
	}

	return body["__type"]
}

func assertServiceErrorCode(t *testing.T, err error, want string) {
	t.Helper()

	var svcErr *ServiceError
	if !errors.As(err, &svcErr) || svcErr.Code != want {
		t.Errorf("error = %v, want code %s", err, want)
	}
}
