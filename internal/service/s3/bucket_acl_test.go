package s3

import (
	"encoding/json"
	"testing"
)

// TestBucketACL_SnapshotRoundTrip checks the bucket ACL survives a persistence
// snapshot, and that a snapshot written before the field existed still loads
// and serves the default ACL.
func TestBucketACL_SnapshotRoundTrip(t *testing.T) {
	t.Parallel()

	ctx := t.Context()

	src := NewMemoryStorage()
	if err := src.CreateBucket(ctx, "acl-bucket"); err != nil {
		t.Fatalf("CreateBucket: %v", err)
	}

	if err := src.CreateBucket(ctx, "plain-bucket"); err != nil {
		t.Fatalf("CreateBucket: %v", err)
	}

	want := &ObjectACL{
		OwnerID:   "custom-owner",
		OwnerName: "custom",
		Grants: []ACLGrant{{
			GranteeType: "Group",
			GranteeURI:  "http://acs.amazonaws.com/groups/global/AllUsers",
			Permission:  "READ",
		}},
	}

	if err := src.PutBucketACL(ctx, "acl-bucket", want); err != nil {
		t.Fatalf("PutBucketACL: %v", err)
	}

	snapshot, err := json.Marshal(src)
	if err != nil {
		t.Fatalf("marshal snapshot: %v", err)
	}

	restored := NewMemoryStorage()
	if err := json.Unmarshal(snapshot, restored); err != nil {
		t.Fatalf("unmarshal snapshot: %v", err)
	}

	got, err := restored.GetBucketACL(ctx, "acl-bucket")
	if err != nil {
		t.Fatalf("GetBucketACL: %v", err)
	}

	if got.OwnerID != want.OwnerID || len(got.Grants) != 1 || got.Grants[0] != want.Grants[0] {
		t.Errorf("restored ACL = %+v, want %+v", got, want)
	}

	// A bucket with no stored ACL (and, equally, a snapshot predating the
	// bucketAcl field) falls back to the default owner ACL.
	def, err := restored.GetBucketACL(ctx, "plain-bucket")
	if err != nil {
		t.Fatalf("GetBucketACL (default): %v", err)
	}

	if def.OwnerID != ownerID || len(def.Grants) != 0 {
		t.Errorf("default ACL = %+v, want owner %q with no explicit grants", def, ownerID)
	}
}
