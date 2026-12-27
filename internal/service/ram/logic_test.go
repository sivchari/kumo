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

func TestPrincipalEntity_Kinds(t *testing.T) {
	t.Parallel()

	tests := []struct {
		id           string
		wantExternal bool
		wantCode     string
	}{
		{id: testAccount},
		{id: testOtherAccount, wantExternal: true},
		{id: "arn:aws:organizations::111111111111:organization/o-abc"},
		{id: "arn:aws:organizations::111111111111:ou/o-abc/ou-def"},
		{id: "arn:aws:iam::000000000000:role/reader"},
		{id: "arn:aws:iam::111111111111:user/reader", wantExternal: true},
		{id: testService},
		{id: "arn:aws:s3:::bucket", wantCode: errInvalidParameter},
		{id: "arn:broken", wantCode: errMalformedArn},
		{id: "1234", wantCode: errInvalidParameter},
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

func TestPrincipalEntity_OrganizationAccountIsInternal(t *testing.T) {
	t.Parallel()

	member := func(accountID string) bool { return accountID == testOtherAccount }

	for _, id := range []string{testOtherAccount, "arn:aws:iam::111111111111:role/reader"} {
		got, err := principalEntity(id, member)
		if err != nil || got.External {
			t.Errorf("principalEntity(%s) = %+v, %v; want an internal principal", id, got, err)
		}
	}
}

func TestResourceEntity_Ownership(t *testing.T) {
	t.Parallel()

	tests := []struct {
		arn      string
		wantType string
		wantCode string
	}{
		{arn: testSubnet, wantType: typeEC2Subnet},
		{arn: "arn:aws:license-manager:us-east-1:000000000000:license-configuration:lic-1", wantType: typeLicenseConfiguration},
		{arn: "arn:aws:glue:us-east-1:000000000000:catalog", wantType: typeGlueCatalog},
		{arn: "arn:aws:glue:us-east-1:000000000000:table/db/name", wantType: typeGlueTable},
		{arn: "arn:aws:s3:::bucket", wantCode: errInvalidParameter},
		{arn: "arn:aws:ec2:us-east-1:111111111111:subnet/subnet-1", wantType: typeEC2Subnet, wantCode: errOperationNotPermitted},
		{arn: "subnet-1", wantCode: errMalformedArn},
	}

	for _, tt := range tests {
		t.Run(tt.arn, func(t *testing.T) {
			t.Parallel()

			if got, _ := resourceTypeOf(tt.arn); got != tt.wantType {
				t.Errorf("resourceTypeOf = %q, want %q", got, tt.wantType)
			}

			_, err := resourceEntity(tt.arn, testAccount)
			if code := errorCode(err); code != tt.wantCode {
				t.Errorf("code = %q, want %q", code, tt.wantCode)
			}
		})
	}
}

func TestManagedPermissions_Catalog(t *testing.T) {
	t.Parallel()

	for i := range managedPermissions {
		p := &managedPermissions[i]
		if _, ok := shareableType(p.resourceType); !ok {
			t.Errorf("%s is for %s, which cannot be shared", p.name, p.resourceType)
		}
	}

	names := make([]string, 0, len(managedPermissions))
	for i := range managedPermissions {
		names = append(names, managedPermissions[i].name)
	}

	if !slices.IsSorted(names) {
		t.Errorf("managedPermissions is not ordered by name: %v", names)
	}
}

func TestUsesPermission_Version(t *testing.T) {
	t.Parallel()

	arn := managedPermissionPrefix + "AWSRAMPermissionGlueDatabaseReadWrite"
	share := &Share{Permissions: []SharePermission{{ARN: arn}}}
	one, two := 1, 2

	tests := []struct {
		name    string
		version *int
		want    bool
	}{
		{name: "any version", want: true},
		{name: "the version it has", version: &two, want: true},
		{name: "another version", version: &one},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := usesPermission(share, arn, tt.version); got != tt.want {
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

func TestPaginate_Walk(t *testing.T) {
	t.Parallel()

	first, next := walk(t, "", "c", "a", "b")
	if !slices.Equal(first, []string{"a", "b"}) || next == "" {
		t.Fatalf("first page = %v, %q", first, next)
	}

	second, last := walk(t, next, "c", "a", "b")
	if !slices.Equal(second, []string{"c"}) || last != "" {
		t.Fatalf("second page = %v, %q", second, last)
	}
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

func TestPaginate_Rejects(t *testing.T) {
	t.Parallel()

	_, next := walk(t, "", "a", "b", "c")
	zero, tooMany := 0, maxPageSize+1

	tests := []struct {
		name     string
		page     PageRequest
		wantCode string
	}{
		{name: "token of another listing", page: PageRequest{NextToken: next}, wantCode: errInvalidNextToken},
		{name: "not a token", page: PageRequest{NextToken: "bogus"}, wantCode: errInvalidNextToken},
		{name: "no results", page: PageRequest{MaxResults: &zero}, wantCode: errInvalidParameter},
		{name: "too many results", page: PageRequest{MaxResults: &tooMany}, wantCode: errInvalidParameter},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			_, _, err := paginate([]listed[string]{}, "other", tt.page)
			if code := errorCode(err); code != tt.wantCode {
				t.Errorf("code = %q, want %q", code, tt.wantCode)
			}
		})
	}
}

func TestListingID_BoundToOperationAndArguments(t *testing.T) {
	t.Parallel()

	id := func(operation, owner string, maxResults int) string {
		req := &ListPrincipalsRequest{ResourceOwner: owner, PageRequest: PageRequest{MaxResults: &maxResults}}
		req.take()

		got, err := listingID(operation, req)
		if err != nil {
			t.Fatalf("listingID: %v", err)
		}

		return got
	}

	base := id("ListPrincipals", ownerSelf, 1)
	if base != id("ListPrincipals", ownerSelf, 2) {
		t.Error("the page size changes the listing")
	}

	if base == id("ListResources", ownerSelf, 1) || base == id("ListPrincipals", ownerOtherAccounts, 1) {
		t.Error("another operation or argument names the same listing")
	}
}

func TestMemoryStorage_LastSource(t *testing.T) {
	t.Parallel()

	source := entity{Type: associationSource, ID: testAccount}
	other := entity{Type: associationSource, ID: testOtherAccount}
	principal := entity{Type: associationPrincipal, ID: testService}

	tests := []struct {
		name     string
		entities []entity
		wantCode string
	}{
		{name: "last source", entities: []entity{source, other}, wantCode: errOperationNotPermitted},
		{name: "one of two", entities: []entity{source}},
		{name: "service principal alone", entities: []entity{principal}},
		{name: "everything", entities: []entity{source, other, principal}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			store := NewMemoryStorage()

			share, err := store.CreateResourceShare(t.Context(), &ShareSpec{
				Name: "share", Entities: []entity{principal, source, other},
			})
			if err != nil {
				t.Fatalf("CreateResourceShare: %v", err)
			}

			_, err = store.DisassociateResourceShare(t.Context(), share.ARN, tt.entities)
			if code := errorCode(err); code != tt.wantCode {
				t.Errorf("code = %q, want %q", code, tt.wantCode)
			}
		})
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

	if _, conflict := restarted.Replay(t.Context(), "key", "other"); !conflict {
		t.Error("Replay with another fingerprint did not report a conflict")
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
