package ram

import (
	"slices"
	"testing"
	"time"
)

const (
	testAccount      = "000000000000"
	testOtherAccount = "111111111111"
	testSubnet       = "arn:aws:ec2:us-east-1:000000000000:subnet/subnet-1"
	testService      = "pca-connector-ad.amazonaws.com"
)

// onlyOwnAccount is the organization of an account that has none.
func onlyOwnAccount(accountID string) bool {
	return accountID == testAccount
}

func TestPrincipalEntity_ARNs(t *testing.T) {
	t.Parallel()

	tests := []struct {
		id           string
		wantExternal bool
		wantCode     string
	}{
		{id: "arn:aws:organizations::111111111111:organization/o-abc"},
		{id: "arn:aws:iam::000000000000:role/reader"},
		{id: "arn:aws:iam::111111111111:user/reader", wantExternal: true},
		{id: "arn:aws:s3:::bucket", wantCode: errInvalidParameter},
		{id: "arn:broken", wantCode: errMalformedArn},
	}

	for _, tt := range tests {
		t.Run(tt.id, func(t *testing.T) {
			t.Parallel()

			got, err := principalEntity(tt.id, onlyOwnAccount)
			if code := errorCode(err); code != tt.wantCode {
				t.Fatalf("code = %q, want %q", code, tt.wantCode)
			}

			if got.External != tt.wantExternal {
				t.Errorf("External = %v, want %v", got.External, tt.wantExternal)
			}
		})
	}
}

func TestResourceEntity_ARNForms(t *testing.T) {
	t.Parallel()

	tests := []struct {
		arn      string
		wantCode string
	}{
		{arn: "arn:aws:license-manager:us-east-1:000000000000:license-configuration:lic-1"},
		{arn: "arn:aws:glue:us-east-1:000000000000:catalog"},
		{arn: "subnet-1", wantCode: errMalformedArn},
	}

	for _, tt := range tests {
		t.Run(tt.arn, func(t *testing.T) {
			t.Parallel()

			_, err := resourceEntity(tt.arn, testAccount)
			if code := errorCode(err); code != tt.wantCode {
				t.Errorf("code = %q, want %q", code, tt.wantCode)
			}
		})
	}
}

func TestUsesPermission_Filter(t *testing.T) {
	t.Parallel()

	arn := managedPermissionPrefix + "AWSRAMPermissionGlueDatabaseReadWrite"
	share := &Share{Permissions: []SharePermission{{ARN: arn}}}
	one, two := 1, 2

	tests := []struct {
		name    string
		arn     string
		version *int
		want    bool
	}{
		{name: "any version", arn: arn, want: true},
		{name: "the version it has", arn: arn, version: &two, want: true},
		{name: "another version", arn: arn, version: &one},
		{name: "another permission", arn: managedPermissionPrefix + "AWSRAMDefaultPermissionGlueDatabase"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := usesPermission(share, tt.arn, tt.version); got != tt.want {
				t.Errorf("usesPermission = %v, want %v", got, tt.want)
			}
		})
	}
}

// walk returns the page of two items that follows token, and the next token.
func walk(t *testing.T, token string, items ...string) ([]string, string) {
	t.Helper()

	entries := make([]listed[string], 0, len(items))
	for _, item := range items {
		entries = append(entries, listed[string]{key: item, item: item})
	}

	size := 2

	got, next, err := paginate(entries, "listing", PageRequest{MaxResults: &size, NextToken: token})
	if err != nil {
		t.Fatalf("paginate: %v", err)
	}

	return got, next
}

func TestPaginate_TokenOutlivesItsItem(t *testing.T) {
	t.Parallel()

	_, next := walk(t, "", "a", "b", "d")

	// The named item is gone and another one arrived before it.
	got, _ := walk(t, next, "0", "a", "c", "d")
	if !slices.Equal(got, []string{"c", "d"}) {
		t.Errorf("page after a removed item = %v", got)
	}
}

func TestPaginate_NoResults(t *testing.T) {
	t.Parallel()

	zero := 0

	_, _, err := paginate([]listed[string]{}, "listing", PageRequest{MaxResults: &zero})
	if code := errorCode(err); code != errInvalidParameter {
		t.Errorf("code = %q, want %q", code, errInvalidParameter)
	}
}

func TestListingID_OperationNotPageSize(t *testing.T) {
	t.Parallel()

	id := func(operation string, maxResults int) string {
		req := &ListPrincipalsRequest{ResourceOwner: ownerSelf, PageRequest: PageRequest{MaxResults: &maxResults}}
		req.take()

		got, err := listingID(operation, req)
		if err != nil {
			t.Fatalf("listingID: %v", err)
		}

		return got
	}

	base := id("ListPrincipals", 1)
	if base != id("ListPrincipals", 2) {
		t.Error("the page size changes the listing")
	}

	// ListResources takes the same arguments.
	if base == id("ListResources", 1) {
		t.Error("another operation names the same listing")
	}
}

func TestMemoryStorage_OneOfTwoSources(t *testing.T) {
	t.Parallel()

	source := entity{Type: associationSource, ID: testAccount}
	other := entity{Type: associationSource, ID: testOtherAccount}
	principal := entity{Type: associationPrincipal, ID: testService}

	store := NewMemoryStorage()

	share, err := store.CreateResourceShare(t.Context(), &ShareSpec{
		Name: "share", Entities: []entity{principal, source, other},
	})
	if err != nil {
		t.Fatalf("CreateResourceShare: %v", err)
	}

	if _, err := store.DisassociateResourceShare(t.Context(), share.ARN, []entity{source}); err != nil {
		t.Errorf("DisassociateResourceShare: %v", err)
	}
}

func TestMemoryStorage_Restart(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	store := NewMemoryStorage(WithDataDir(dir))

	share := createShare(t, store)
	store.Remember(t.Context(), "key", "fingerprint", []byte(`{"returnValue":true}`))

	if err := store.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	restarted := NewMemoryStorage(WithDataDir(dir))

	got, err := restarted.Share(t.Context(), share.ARN)
	if err != nil {
		t.Fatalf("Share: %v", err)
	}

	if len(got.Associations) != 1 || len(got.Permissions) != 1 || got.Name != share.Name {
		t.Errorf("restored share = %+v", got)
	}

	response, conflict := restarted.Replay(t.Context(), "key", "fingerprint")
	if conflict || string(response) != `{"returnValue":true}` {
		t.Errorf("Replay = %s, %v", response, conflict)
	}
}

func TestMemoryStorage_Retention(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC)
	store := NewMemoryStorage()
	store.now = func() time.Time { return now }

	share := createShare(t, store)
	store.Remember(t.Context(), "key", "fingerprint", []byte(`{}`))

	if err := store.DeleteResourceShare(t.Context(), share.ARN); err != nil {
		t.Fatalf("DeleteResourceShare: %v", err)
	}

	now = now.Add(deletedRetention - time.Second)

	if got, err := store.Share(t.Context(), share.ARN); err != nil || got.Status != statusDeleted {
		t.Fatalf("Share before the retention ends = %q, %v", got.Status, err)
	}

	now = now.Add(time.Second)

	if _, err := store.Share(t.Context(), share.ARN); errorCode(err) != errUnknownResource {
		t.Errorf("Share after the retention ends: %v", err)
	}

	if got := store.Shares(t.Context()); len(got) != 0 {
		t.Errorf("Shares after the retention ends = %v", got)
	}

	now = now.Add(tokenRetention)

	if response, conflict := store.Replay(t.Context(), "key", "other"); conflict || response != nil {
		t.Errorf("Replay of an expired token = %s, %v", response, conflict)
	}
}

// createShare creates a share of one subnet.
func createShare(t *testing.T, store Storage) Share {
	t.Helper()

	share, err := store.CreateResourceShare(t.Context(), &ShareSpec{
		Name:     "share",
		Entities: []entity{{Type: associationResource, ID: testSubnet}},
	})
	if err != nil {
		t.Fatalf("CreateResourceShare: %v", err)
	}

	return share
}

func errorCode(err *Error) string {
	if err == nil {
		return ""
	}

	return err.Code
}
