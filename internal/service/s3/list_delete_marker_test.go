package s3

import (
	"context"
	"strings"
	"testing"
)

func TestListObjectsSkipsDeletedKeysInVersionedBucket(t *testing.T) {
	t.Parallel()

	store := NewMemoryStorage()
	ctx := context.Background()

	if err := store.CreateBucket(ctx, "b"); err != nil {
		t.Fatalf("CreateBucket: %v", err)
	}

	if err := store.PutBucketVersioning(ctx, "b", "Enabled"); err != nil {
		t.Fatalf("PutBucketVersioning: %v", err)
	}

	for _, key := range []string{"dir/a.txt", "keep.txt"} {
		if _, err := store.PutObject(ctx, "b", key, strings.NewReader("x"), nil); err != nil {
			t.Fatalf("PutObject %s: %v", key, err)
		}
	}

	if _, err := store.DeleteObject(ctx, "b", "dir/a.txt"); err != nil {
		t.Fatalf("DeleteObject: %v", err)
	}

	objects, _, err := store.ListObjects(ctx, "b", "", "", 0)
	if err != nil {
		t.Fatalf("ListObjects: %v", err)
	}

	if len(objects) != 1 || objects[0].Key != "keep.txt" {
		t.Fatalf("ListObjects: got %v, want only keep.txt", objects)
	}

	_, prefixes, err := store.ListObjects(ctx, "b", "", "/", 0)
	if err != nil {
		t.Fatalf("ListObjects with delimiter: %v", err)
	}

	if len(prefixes) != 0 {
		t.Fatalf("common prefixes: got %v, want none", prefixes)
	}
}
