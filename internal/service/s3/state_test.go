package s3

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// closeAndReload restarts the storage of dir.
func closeAndReload(t *testing.T, s *MemoryStorage, dir string) *MemoryStorage {
	t.Helper()

	if err := s.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	return reload(t, dir)
}

// After a restart, a change to the current object is also one to the version it
// is.
func TestMemoryStorage_CurrentObjectStaysItsVersionAfterRestart(t *testing.T) {
	dir := t.TempDir()
	s := reload(t, dir)
	ctx := t.Context()

	if err := s.CreateBucket(ctx, "b"); err != nil {
		t.Fatal(err)
	}

	if err := s.PutBucketVersioning(ctx, "b", VersioningEnabled); err != nil {
		t.Fatal(err)
	}

	obj := putBody(t, s, "b", "k", "body", nil)
	s = closeAndReload(t, s, dir)

	if err := s.PutObjectTagging(ctx, "b", "k", "", map[string]string{"team": "core"}); err != nil {
		t.Fatal(err)
	}

	version, err := s.GetObjectVersion(ctx, "b", "k", obj.VersionID)
	if err != nil {
		t.Fatal(err)
	}

	if version.Tags["team"] != "core" {
		t.Errorf("tags of version %s = %v", obj.VersionID, version.Tags)
	}
}

// A multipart upload is completed after a restart, and an upload started then
// is still listed after it, also if the clock was set back in between.
func TestMemoryStorage_MultipartUploadSurvivesRestart(t *testing.T) {
	dir := t.TempDir()
	s := reload(t, dir)
	ctx := t.Context()

	if err := s.CreateBucket(ctx, "b"); err != nil {
		t.Fatal(err)
	}

	s.lastUploadNanos = time.Now().Add(time.Hour).UnixNano()

	upload, err := s.CreateMultipartUpload(ctx, "b", "k", map[string]string{"Content-Type": "text/plain"})
	if err != nil {
		t.Fatal(err)
	}

	part, err := s.UploadPart(ctx, "b", "k", upload.UploadID, 1, strings.NewReader("uploaded before the restart"))
	if err != nil {
		t.Fatal(err)
	}

	s = closeAndReload(t, s, dir)

	later, err := s.CreateMultipartUpload(ctx, "b", "k", nil)
	if err != nil || later.UploadID <= upload.UploadID {
		t.Errorf("upload started after the restart = %v, %v", later, err)
	}

	obj, err := s.CompleteMultipartUpload(ctx, "b", "k", upload.UploadID, []PartRequest{{PartNumber: 1, ETag: part.ETag}})
	if err != nil {
		t.Fatal(err)
	}

	got, err := s.GetObject(ctx, "b", "k")
	assertBody(t, got, err, "uploaded before the restart")

	if obj.ContentType != "text/plain" {
		t.Errorf("Content-Type = %q", obj.ContentType)
	}
}

// The ACL and restore state that a snapshot of an older kumo keeps by key become
// those of the current object.
func TestMemoryStorage_LegacyKeyStateMovesToTheObject(t *testing.T) {
	dir := t.TempDir()
	legacy := `{"buckets":{"b":{"name":"b","objects":{"k":{"Key":"k"}},` +
		`"objectAcls":{"k":{"OwnerID":"someone"}},"objectRestores":{"k":{"tier":"Bulk"}}}}}`

	if err := os.WriteFile(filepath.Join(dir, snapshotFile), []byte(legacy), 0o600); err != nil {
		t.Fatalf("write legacy snapshot: %v", err)
	}

	obj, err := reload(t, dir).HeadObject(t.Context(), "b", "k")
	if err != nil {
		t.Fatal(err)
	}

	if obj.ACL == nil || obj.ACL.OwnerID != "someone" || obj.Restore == nil || obj.Restore.Tier != "Bulk" {
		t.Errorf("ACL = %+v, restore = %+v", obj.ACL, obj.Restore)
	}
}

// getterResult is what a getter returned, and a change a caller could make to it.
type getterResult struct {
	value  any
	change func()
}

// storedEverything returns a storage with a value behind each getter, and the
// getters.
func storedEverything(t *testing.T) map[string]func() getterResult {
	t.Helper()

	s := NewMemoryStorage()
	ctx := t.Context()
	tags := map[string]string{"a": "b"}

	if err := s.CreateBucket(ctx, "b"); err != nil {
		t.Fatal(err)
	}

	putBody(t, s, "b", "k", "body", map[string]string{"m": "v"})
	s.SetCORSConfiguration(ctx, "b", []CORSRule{{AllowedOrigins: []string{"*"}}})
	s.SetQueueConfigurations(ctx, "b", []QueueConfiguration{{Events: []string{"s3:ObjectCreated:*"}}})

	upload, err := s.CreateMultipartUpload(ctx, "b", "u", map[string]string{"m": "v"})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := s.UploadPart(ctx, "b", "u", upload.UploadID, 1, strings.NewReader("part")); err != nil {
		t.Fatal(err)
	}

	for _, err := range []error{
		s.PutObjectTagging(ctx, "b", "k", "", tags),
		s.PutObjectACL(ctx, "b", "k", "", defaultACL()),
		s.PutBucketTagging(ctx, "b", map[string]string{"a": "b"}),
		s.PutBucketACL(ctx, "b", defaultACL()),
		s.PutBucketLifecycle(ctx, "b", &LifecycleConfiguration{Rules: []LifecycleRule{{ID: "rule"}}}),
		s.PutBucketWebsite(ctx, "b", &WebsiteConfiguration{}),
		s.PutBucketObjectLockConfiguration(ctx, "b", &ObjectLockConfiguration{}),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}

	getters := objectGetters(t, s, upload.UploadID)
	maps.Copy(getters, bucketGetters(t, s))

	return getters
}

// objectGetters returns the getters of an object and of a multipart upload.
func objectGetters(t *testing.T, s *MemoryStorage, uploadID string) map[string]func() getterResult {
	t.Helper()

	ctx := t.Context()

	return map[string]func() getterResult{
		"object": func() getterResult {
			v, _ := s.GetObject(ctx, "b", "k")

			return getterResult{v, func() { v.Metadata["m"], v.Tags["a"], v.ACL.OwnerID = "x", "x", "x" }}
		},
		"object metadata": func() getterResult {
			v, _ := s.HeadObject(ctx, "b", "k")

			return getterResult{v, func() { v.Metadata["m"] = "x" }}
		},
		"object tags": func() getterResult {
			v, _ := s.GetObjectTagging(ctx, "b", "k", "")

			return getterResult{v, func() { v["a"] = "x" }}
		},
		"object ACL": func() getterResult {
			v, _ := s.GetObjectACL(ctx, "b", "k", "")

			return getterResult{v, func() { v.OwnerID = "x" }}
		},
		"uploads": func() getterResult {
			v, _ := s.ListMultipartUploads(ctx, "b", "", 0)

			return getterResult{v, func() { v[0].Metadata["m"], v[0].Parts[1].ETag = "x", "x" }}
		},
		"parts": func() getterResult {
			v, _ := s.ListParts(ctx, "b", "u", uploadID, 0)

			return getterResult{v, func() { v[0].ETag = "x" }}
		},
	}
}

// bucketGetters returns the getters of a bucket's configuration.
func bucketGetters(t *testing.T, s *MemoryStorage) map[string]func() getterResult {
	t.Helper()

	ctx := t.Context()

	return map[string]func() getterResult{
		"bucket tags": func() getterResult {
			v, _ := s.GetBucketTagging(ctx, "b")

			return getterResult{v, func() { v["a"] = "x" }}
		},
		"bucket ACL": func() getterResult {
			v, _ := s.GetBucketACL(ctx, "b")

			return getterResult{v, func() { v.OwnerID = "x" }}
		},
		"lifecycle": func() getterResult {
			v, _ := s.GetBucketLifecycle(ctx, "b")

			return getterResult{v, func() { v.Rules[0].ID = "x" }}
		},
		"website": func() getterResult {
			v, _ := s.GetBucketWebsite(ctx, "b")

			return getterResult{v, func() { v.Xmlns = "x" }}
		},
		"object lock": func() getterResult {
			v, _ := s.GetBucketObjectLockConfiguration(ctx, "b")

			return getterResult{v, func() { v.Xmlns = "x" }}
		},
		"CORS": func() getterResult {
			v := s.GetCORSRules(ctx, "b")

			return getterResult{v, func() { v[0].AllowedOrigins[0] = "x" }}
		},
		"notifications": func() getterResult {
			v := s.GetQueueConfigurations(ctx, "b")

			return getterResult{v, func() { v[0].Events[0] = "x" }}
		},
	}
}

// A caller can change what a getter returned without changing what is stored.
func TestMemoryStorage_GettersReturnCopies(t *testing.T) {
	encode := func(v any) string {
		data, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}

		return string(data)
	}

	for name, get := range storedEverything(t) {
		first := get()
		want := encode(first.value)
		first.change()

		if got := encode(get().value); got != want {
			t.Errorf("%s: stored value changed to %s", name, got)
		}
	}
}
