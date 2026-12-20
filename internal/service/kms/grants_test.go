package kms

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const testGranteeARN = "arn:aws:iam::000000000000:role/grantee"

func newGrantTestKey(t *testing.T, storage *MemoryStorage) *Key {
	t.Helper()

	key, err := storage.CreateKey(t.Context(), &CreateKeyRequest{})
	if err != nil {
		t.Fatalf("CreateKey: %v", err)
	}

	return key
}

func TestGrant_SurvivesPersistence(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	original := NewMemoryStorage()
	key := newGrantTestKey(t, original)

	grant, _, err := original.CreateGrant(ctx, key.KeyID, &CreateGrantParams{
		GranteePrincipal: testGranteeARN,
		Operations:       []string{opEncrypt, opDecrypt},
		Constraints:      &GrantConstraints{EncryptionContextSubset: map[string]string{"purpose": "test"}},
	})
	if err != nil {
		t.Fatalf("CreateGrant: %v", err)
	}

	data, err := json.Marshal(original)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}

	restored := NewMemoryStorage()
	if err := json.Unmarshal(data, restored); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}

	grants, _, err := restored.ListGrants(ctx, key.KeyID, &ListGrantsFilter{}, GrantPage{Limit: defaultGrantPageSize})
	if err != nil {
		t.Fatalf("ListGrants: %v", err)
	}

	if len(grants) != 1 || grants[0].GrantID != grant.GrantID || grants[0].Constraints.EncryptionContextSubset["purpose"] != "test" {
		t.Errorf("restored grants = %+v, want the grant %s with its constraint", grants, grant.GrantID)
	}

	if got, want := strings.Join(grants[0].Operations, ","), "Decrypt,Encrypt"; got != want {
		t.Errorf("operations = %s, want %s (enum order)", got, want)
	}
}

func TestCreateGrant_NamedGrantKeepsItsIDAfterRevoke(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	storage := NewMemoryStorage()
	key := newGrantTestKey(t, storage)
	params := func() *CreateGrantParams {
		return &CreateGrantParams{GranteePrincipal: testGranteeARN, Operations: []string{opEncrypt}, Name: "named"}
	}

	first, _, err := storage.CreateGrant(ctx, key.KeyID, params())
	if err != nil {
		t.Fatalf("CreateGrant: %v", err)
	}

	retry, _, err := storage.CreateGrant(ctx, key.KeyID, params())
	if err != nil {
		t.Fatalf("CreateGrant retry: %v", err)
	}

	if retry.GrantID != first.GrantID || len(key.Grants) != 1 {
		t.Fatalf("retry returned %s with %d grants, want %s with 1", retry.GrantID, len(key.Grants), first.GrantID)
	}

	if err := storage.RevokeGrant(ctx, key.KeyID, first.GrantID, false); err != nil {
		t.Fatalf("RevokeGrant: %v", err)
	}

	recreated, _, err := storage.CreateGrant(ctx, key.KeyID, params())
	if err != nil {
		t.Fatalf("CreateGrant after revoke: %v", err)
	}

	if recreated.GrantID != first.GrantID {
		t.Errorf("recreated grant ID = %s, want %s", recreated.GrantID, first.GrantID)
	}

	changed := params()
	changed.Operations = []string{opDecrypt}

	other, _, err := storage.CreateGrant(ctx, key.KeyID, changed)
	if err != nil {
		t.Fatalf("CreateGrant with other operations: %v", err)
	}

	if other.GrantID == first.GrantID {
		t.Error("a named grant with other parameters reused the grant ID")
	}
}

func TestCreateGrant_UnnamedGrantsAreDistinct(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	storage := NewMemoryStorage()
	key := newGrantTestKey(t, storage)
	params := &CreateGrantParams{GranteePrincipal: testGranteeARN, Operations: []string{opEncrypt}}

	first, _, err := storage.CreateGrant(ctx, key.KeyID, params)
	if err != nil {
		t.Fatalf("CreateGrant: %v", err)
	}

	second, _, err := storage.CreateGrant(ctx, key.KeyID, params)
	if err != nil {
		t.Fatalf("CreateGrant: %v", err)
	}

	if first.GrantID == second.GrantID || !isGrantID(first.GrantID) || !isGrantID(second.GrantID) {
		t.Errorf("grant IDs %q and %q must be distinct 64 character hex strings", first.GrantID, second.GrantID)
	}
}

func TestCreateGrant_LimitExceeded(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	storage := NewMemoryStorage()
	key := newGrantTestKey(t, storage)

	for range maxGrantsPerKey {
		key.Grants = append(key.Grants, &Grant{GrantID: "filler", KeyID: key.KeyID})
	}

	_, _, err := storage.CreateGrant(ctx, key.KeyID, &CreateGrantParams{GranteePrincipal: testGranteeARN, Operations: []string{opEncrypt}})
	assertServiceErrorCode(t, err, errLimitExceeded)
}

func TestListGrants_MarkerSurvivesRevokingTheLastListedGrant(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	storage := NewMemoryStorage()
	key := newGrantTestKey(t, storage)

	for range 3 {
		if _, _, err := storage.CreateGrant(ctx, key.KeyID, &CreateGrantParams{GranteePrincipal: testGranteeARN, Operations: []string{opEncrypt}}); err != nil {
			t.Fatalf("CreateGrant: %v", err)
		}
	}

	firstPage, marker, err := storage.ListGrants(ctx, key.KeyID, &ListGrantsFilter{}, GrantPage{Limit: 2})
	if err != nil || len(firstPage) != 2 || marker == "" {
		t.Fatalf("first page = %d grants, marker %q, err %v; want 2 grants and a marker", len(firstPage), marker, err)
	}

	if err := storage.RevokeGrant(ctx, key.KeyID, firstPage[1].GrantID, false); err != nil {
		t.Fatalf("RevokeGrant: %v", err)
	}

	secondPage, marker, err := storage.ListGrants(ctx, key.KeyID, &ListGrantsFilter{}, GrantPage{Limit: 2, Marker: marker})
	if err != nil || len(secondPage) != 1 || marker != "" {
		t.Fatalf("second page = %d grants, marker %q, err %v; want the 1 remaining grant and no marker", len(secondPage), marker, err)
	}

	_, _, err = storage.ListGrants(ctx, key.KeyID, &ListGrantsFilter{}, GrantPage{Limit: 2, Marker: "not-a-marker"})
	assertServiceErrorCode(t, err, errInvalidMarker)
}

func TestRetireGrant_ByTokenAndByKeyAndGrantID(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	storage := NewMemoryStorage()
	key := newGrantTestKey(t, storage)
	params := &CreateGrantParams{GranteePrincipal: testGranteeARN, Operations: []string{opEncrypt}}

	byToken, _, err := storage.CreateGrant(ctx, key.KeyID, params)
	if err != nil {
		t.Fatalf("CreateGrant: %v", err)
	}

	token, err := newGrantToken(byToken.GrantID)
	if err != nil {
		t.Fatalf("newGrantToken: %v", err)
	}

	if err := storage.RetireGrant(ctx, &RetireGrantParams{GrantToken: token}); err != nil {
		t.Fatalf("RetireGrant by token: %v", err)
	}

	assertServiceErrorCode(t, storage.RetireGrant(ctx, &RetireGrantParams{GrantToken: token}), errInvalidGrantToken)
	assertServiceErrorCode(t, storage.RetireGrant(ctx, &RetireGrantParams{GrantToken: "garbage"}), errInvalidGrantToken)

	byID, _, err := storage.CreateGrant(ctx, key.KeyID, params)
	if err != nil {
		t.Fatalf("CreateGrant: %v", err)
	}

	assertServiceErrorCode(t, storage.RetireGrant(ctx, &RetireGrantParams{KeyID: key.KeyID, GrantID: byID.GrantID}), errNotFound)

	if err := storage.RetireGrant(ctx, &RetireGrantParams{KeyID: key.Arn, GrantID: byID.GrantID}); err != nil {
		t.Fatalf("RetireGrant by key ARN and grant ID: %v", err)
	}

	assertServiceErrorCode(t, storage.RetireGrant(ctx, &RetireGrantParams{KeyID: key.Arn, GrantID: byID.GrantID}), errAccessDenied)
}

func TestListRetirableGrants_FiltersAcrossKeys(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	storage := NewMemoryStorage()
	retiring := "arn:aws:iam::000000000000:user/retirer"

	for range 2 {
		key := newGrantTestKey(t, storage)

		if _, _, err := storage.CreateGrant(ctx, key.KeyID, &CreateGrantParams{
			GranteePrincipal:  testGranteeARN,
			RetiringPrincipal: retiring,
			Operations:        []string{opEncrypt},
		}); err != nil {
			t.Fatalf("CreateGrant: %v", err)
		}
	}

	if _, _, err := storage.CreateGrant(ctx, newGrantTestKey(t, storage).KeyID, &CreateGrantParams{GranteePrincipal: testGranteeARN, Operations: []string{opEncrypt}}); err != nil {
		t.Fatalf("CreateGrant: %v", err)
	}

	grants, _, err := storage.ListRetirableGrants(ctx, retiring, "", GrantPage{Limit: defaultGrantPageSize})
	if err != nil {
		t.Fatalf("ListRetirableGrants: %v", err)
	}

	if len(grants) != 2 {
		t.Errorf("retirable grants = %d, want 2", len(grants))
	}
}

func TestCreateGrant_RejectsOperationsTheKeyDoesNotSupport(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	storage := NewMemoryStorage()
	symmetric := newGrantTestKey(t, storage)

	signing, err := storage.CreateKey(ctx, &CreateKeyRequest{KeyUsage: string(KeyUsageSignVerify), KeySpec: string(KeySpecECCNistP256)})
	if err != nil {
		t.Fatalf("CreateKey: %v", err)
	}

	for _, tc := range []struct {
		name      string
		key       *Key
		operation string
	}{
		{"sign on a symmetric key", symmetric, opSign},
		{"generate data key on a signing key", signing, opGenerateDataKey},
		{"encrypt on a signing key", signing, opEncrypt},
	} {
		_, _, err := storage.CreateGrant(ctx, tc.key.KeyID, &CreateGrantParams{GranteePrincipal: testGranteeARN, Operations: []string{tc.operation}})
		if err == nil {
			t.Errorf("%s: expected an error", tc.name)

			continue
		}

		assertServiceErrorCode(t, err, errValidation)
	}

	for _, operation := range []string{opCreateGrant, opRetireGrant, opDescribeKey} {
		if _, _, err := storage.CreateGrant(ctx, signing.KeyID, &CreateGrantParams{GranteePrincipal: testGranteeARN, Operations: []string{operation}}); err != nil {
			t.Errorf("management operation %s on a signing key: %v", operation, err)
		}
	}
}

const (
	testServicePrincipal = "ec2.amazonaws.com"
	testRetiringARN      = "arn:aws:iam::000000000000:user/retirer"
	testSourceARN        = "arn:aws:ec2:us-east-1:000000000000:instance/i-1"
)

func ptr[T any](v T) *T { return &v }

func TestGrantAPI_RejectsInvalidMemberCombinations(t *testing.T) {
	t.Parallel()

	svc := New(NewMemoryStorage())
	keyID := createKeyViaAPI(t, svc)
	operations := []string{opEncrypt}
	source := &GrantConstraints{SourceArn: testSourceARN}

	cases := []struct {
		name     string
		req      CreateGrantRequest
		wantCode string
	}{
		{"grantee principal and service principal together", CreateGrantRequest{GranteePrincipal: ptr(testGranteeARN), GranteeServicePrincipal: ptr(testServicePrincipal), Operations: operations}, errValidation},
		{"no grantee", CreateGrantRequest{Operations: operations}, errValidation},
		{"service grantee without SourceArn", CreateGrantRequest{GranteeServicePrincipal: ptr(testServicePrincipal), RetiringPrincipal: ptr(testRetiringARN), Operations: operations}, errValidation},
		{"service grantee without a retiring principal", CreateGrantRequest{GranteeServicePrincipal: ptr(testServicePrincipal), Constraints: source, Operations: operations}, errValidation},
		{"both retiring principals", CreateGrantRequest{GranteePrincipal: ptr(testGranteeARN), RetiringPrincipal: ptr(testRetiringARN), RetiringServicePrincipal: ptr(testServicePrincipal), Operations: operations}, errValidation},
		{"service principal pattern", CreateGrantRequest{GranteeServicePrincipal: ptr("not a service"), Operations: operations}, errValidation},
		{"grantee is not an ARN", CreateGrantRequest{GranteePrincipal: ptr("someone"), Operations: operations}, errInvalidArn},
		{"unknown operation", CreateGrantRequest{GranteePrincipal: ptr(testGranteeARN), Operations: []string{"Teleport"}}, errValidation},
		{"operations missing", CreateGrantRequest{GranteePrincipal: ptr(testGranteeARN)}, errValidation},
	}

	for _, tc := range cases {
		tc.req.KeyID = keyID

		rec := callKMS(t, svc, "CreateGrant", tc.req)
		if got := errorCodeOf(t, rec); got != tc.wantCode {
			t.Errorf("%s: error code = %q (status %d), want %q", tc.name, got, rec.Code, tc.wantCode)
		}
	}
}

func TestGrantAPI_ServicePrincipalGrant(t *testing.T) {
	t.Parallel()

	svc := New(NewMemoryStorage())
	keyID := createKeyViaAPI(t, svc)

	valid := CreateGrantRequest{
		KeyID:                   keyID,
		GranteeServicePrincipal: ptr(testServicePrincipal),
		RetiringPrincipal:       ptr(testRetiringARN),
		Constraints:             &GrantConstraints{SourceArn: testSourceARN},
		Operations:              []string{opEncrypt},
	}

	if rec := callKMS(t, svc, "CreateGrant", valid); rec.Code != http.StatusOK {
		t.Fatalf("CreateGrant for a service principal: status %d, body %s", rec.Code, rec.Body)
	}

	rec := callKMS(t, svc, "ListGrants", ListGrantsRequest{KeyID: keyID, GranteeServicePrincipal: ptr(testServicePrincipal)})

	var listed ListGrantsResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &listed); err != nil {
		t.Fatalf("decode ListGrants: %v", err)
	}

	if len(listed.Grants) != 1 || listed.GrantCount != 1 {
		t.Fatalf("ListGrants = %+v, want the one service grant", listed)
	}

	entry := listed.Grants[0]
	if entry.GranteePrincipal != testServicePrincipal || entry.GranteeServicePrincipal != testServicePrincipal || entry.Constraints.SourceArn != testSourceARN {
		t.Errorf("entry = %+v, want the service principal reported as grantee with its SourceArn", entry)
	}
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

	var body ErrorResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode error body %s: %v", rec.Body, err)
	}

	return body.Type
}

func assertServiceErrorCode(t *testing.T, err error, want string) {
	t.Helper()

	var svcErr *ServiceError
	if !errors.As(err, &svcErr) || svcErr.Code != want {
		t.Errorf("error = %v, want code %s", err, want)
	}
}
