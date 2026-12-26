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
)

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
		{id: "pca-connector-ad.amazonaws.com"},
		{id: "arn:aws:s3:::bucket", wantCode: errInvalidParameter},
		{id: "arn:broken", wantCode: errMalformedArn},
		{id: "1234", wantCode: errInvalidParameter},
	}

	for _, tt := range tests {
		t.Run(tt.id, func(t *testing.T) {
			t.Parallel()

			got, err := principalEntity(tt.id, testAccount)
			if code := errorCode(err); code != tt.wantCode {
				t.Fatalf("code = %q, want %q", code, tt.wantCode)
			}

			if got.External != tt.wantExternal {
				t.Errorf("External = %v, want %v", got.External, tt.wantExternal)
			}
		})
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

	for kind, resourceType := range resourceKinds {
		if _, ok := defaultPermission(resourceType); !ok {
			t.Errorf("%s (%s) has no default permission", kind, resourceType)
		}
	}

	if !slices.IsSortedFunc(managedPermissions, func(a, b managedPermission) int {
		if a.name < b.name {
			return -1
		}

		return 1
	}) {
		t.Error("managedPermissions is not ordered by name")
	}
}

func TestPaginate_Walk(t *testing.T) {
	t.Parallel()

	items := []int{1, 2, 3}
	size := 2

	first, next, err := paginate(items, page{maxResults: &size})
	if err != nil || !slices.Equal(first, []int{1, 2}) || next == "" {
		t.Fatalf("first page = %v, %q, %v", first, next, err)
	}

	second, last, err := paginate(items, page{maxResults: &size, token: next})
	if err != nil || !slices.Equal(second, []int{3}) || last != "" {
		t.Fatalf("second page = %v, %q, %v", second, last, err)
	}

	if _, _, err := paginate(items, page{token: "bogus"}); errorCode(err) != errInvalidNextToken {
		t.Errorf("bogus token: %v", err)
	}

	zero := 0
	if _, _, err := paginate(items, page{maxResults: &zero}); errorCode(err) != errInvalidMaxResults {
		t.Errorf("zero maxResults: %v", err)
	}
}

func TestMemoryStorage_Restart(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	store := NewMemoryStorage(WithDataDir(dir))

	share := createShare(t, store)
	store.Remember("key", "fingerprint", []byte(`{"returnValue":true}`))

	if err := store.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	restarted := NewMemoryStorage(WithDataDir(dir))

	got, err := restarted.Share(share.ARN)
	if err != nil {
		t.Fatalf("Share: %v", err)
	}

	if len(got.Associations) != 1 || len(got.Permissions) != 1 || got.Name != share.Name {
		t.Errorf("restored share = %+v", got)
	}

	if response, err := restarted.Replay("key", "fingerprint"); err != nil || string(response) != `{"returnValue":true}` {
		t.Errorf("Replay = %s, %v", response, err)
	}

	if _, err := restarted.Replay("key", "other"); errorCode(err) != errIdempotentParameterMismatch {
		t.Errorf("Replay with another fingerprint: %v", err)
	}
}

func TestMemoryStorage_Retention(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC)
	store := NewMemoryStorage()
	store.now = func() time.Time { return now }

	share := createShare(t, store)
	store.Remember("key", "fingerprint", []byte(`{}`))

	if err := store.DeleteResourceShare(share.ARN); err != nil {
		t.Fatalf("DeleteResourceShare: %v", err)
	}

	now = now.Add(deletedRetention - time.Second)

	if got, err := store.Share(share.ARN); err != nil || got.Status != statusDeleted {
		t.Fatalf("Share before the retention ends = %q, %v", got.Status, err)
	}

	now = now.Add(time.Second)

	if _, err := store.Share(share.ARN); errorCode(err) != errUnknownResource {
		t.Errorf("Share after the retention ends: %v", err)
	}

	if got := store.Shares(); len(got) != 0 {
		t.Errorf("Shares after the retention ends = %v", got)
	}

	now = now.Add(tokenRetention)

	if response, err := store.Replay("key", "other"); err != nil || response != nil {
		t.Errorf("Replay of an expired token = %s, %v", response, err)
	}
}

// createShare creates a share of one subnet.
func createShare(t *testing.T, store Storage) Share {
	t.Helper()

	share, err := store.CreateResourceShare(&ShareSpec{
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
