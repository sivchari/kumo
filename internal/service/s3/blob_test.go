package s3

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"io/fs"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/sivchari/kumo/internal/storage"
)

// snapshotFile is the metadata snapshot MemoryStorage writes to its data dir.
const snapshotFile = "s3.json"

// reload returns a fresh storage loaded from dir, as a restarted process does.
func reload(t *testing.T, dir string) *MemoryStorage {
	t.Helper()

	s := NewMemoryStorage(WithDataDir(dir))

	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Errorf("close: %v", err)
		}
	})

	return s
}

func putBody(t *testing.T, s *MemoryStorage, bucket, key, body string, metadata map[string]string) *Object {
	t.Helper()

	obj, err := s.PutObject(t.Context(), bucket, key, strings.NewReader(body), metadata)
	if err != nil {
		t.Fatalf("PutObject(%s/%s): %v", bucket, key, err)
	}

	return obj
}

func assertBody(t *testing.T, obj *Object, err error, want string) {
	t.Helper()

	if err != nil {
		t.Errorf("get %q: %v", want, err)
	} else if string(obj.Body) != want {
		t.Errorf("body = %q, want %q", obj.Body, want)
	}
}

// newRestartStorage returns a storage in dir with a versioned bucket that has
// tags and a notification destination, and a plain one.
func newRestartStorage(t *testing.T, dir string) *MemoryStorage {
	t.Helper()

	ctx := t.Context()
	s := NewMemoryStorage(WithDataDir(dir))

	for _, bucket := range []string{"versioned", "plain"} {
		if err := s.CreateBucket(ctx, bucket); err != nil {
			t.Fatalf("CreateBucket: %v", err)
		}
	}

	if err := s.PutBucketVersioning(ctx, "versioned", VersioningEnabled); err != nil {
		t.Fatalf("PutBucketVersioning: %v", err)
	}

	if err := s.PutBucketTagging(ctx, "versioned", map[string]string{"team": "platform"}); err != nil {
		t.Fatalf("PutBucketTagging: %v", err)
	}

	s.SetQueueConfigurations(ctx, "versioned", []QueueConfiguration{{ID: "kept", QueueArn: testQueueArn}})

	return s
}

// With a data dir, everything a client stored is still there after a restart,
// object bodies live only in the blob store, and replaced bodies are removed.
//
// Not parallel: FlushSnapshots writes the pending snapshots of every storage.
func TestMemoryStorage_StateSurvivesRestart(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	s := newRestartStorage(t, dir)

	// What the background flush has written is there without a shutdown.
	storage.FlushSnapshots()
	putBody(t, s, "plain", "flushed", "flushed body", nil)
	storage.FlushSnapshots()

	got, err := reload(t, dir).GetObject(ctx, "plain", "flushed")
	assertBody(t, got, err, "flushed body")

	metadata := map[string]string{}
	(&SystemMetadata{CacheControl: "max-age=60"}).addTo(metadata)

	first := putBody(t, s, "versioned", "k", "first body", nil)
	second := putBody(t, s, "versioned", "k", "second body", metadata)
	putBody(t, s, "plain", "k", "replaced body", nil)
	putBody(t, s, "plain", "k", "replacement", nil)

	upload, err := s.CreateMultipartUpload(ctx, "plain", "assembled", nil)
	if err != nil {
		t.Fatalf("CreateMultipartUpload: %v", err)
	}

	part, err := s.UploadPart(ctx, "plain", "assembled", upload.UploadID, 1, strings.NewReader("uploaded part"))
	if err != nil {
		t.Fatalf("UploadPart: %v", err)
	}

	// Bodies are not held in memory, where they would grow with the data.
	if held := len(s.Buckets["plain"].Objects["k"].Body) + len(part.Body); held != 0 {
		t.Errorf("%d body bytes held in memory", held)
	}

	// A save during an upload keeps its parts.
	putBody(t, s, "plain", "other", "other body", nil)
	storage.FlushSnapshots()

	parts := []PartRequest{{PartNumber: 1, ETag: part.ETag}}
	if _, err := s.CompleteMultipartUpload(ctx, "plain", "assembled", upload.UploadID, parts); err != nil {
		t.Fatalf("CompleteMultipartUpload: %v", err)
	}

	if err := s.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	snapshot, err := os.ReadFile(filepath.Clean(filepath.Join(dir, snapshotFile)))
	if err != nil || bytes.Contains(snapshot, []byte(`"Body"`)) {
		t.Errorf("snapshot holds bodies inline (err %v)", err)
	}

	if _, err := os.Stat(blobPath(dir, bodyRefOf([]byte("replaced body")))); !os.IsNotExist(err) {
		t.Errorf("the replaced body was not removed (err %v)", err)
	}

	assertRestored(t, reload(t, dir), first.VersionID, second.VersionID)
}

// The data of persisted parts is on disk, where the checksums declared of a
// completed upload are computed from.
func TestCompleteMultipartUpload_ChecksumOfPersistedParts(t *testing.T) {
	ctx := t.Context()
	s := NewMemoryStorage(WithDataDir(t.TempDir()))

	t.Cleanup(func() { _ = s.Close() })

	if err := s.CreateBucket(ctx, "b"); err != nil {
		t.Fatal(err)
	}

	upload, err := s.CreateMultipartUpload(ctx, "b", "k", map[string]string{uploadChecksumKey: "crc32"})
	if err != nil {
		t.Fatal(err)
	}

	part, err := s.UploadPart(ctx, "b", "k", upload.UploadID, 1, strings.NewReader("data"))
	if err != nil {
		t.Fatal(err)
	}

	parts := []PartRequest{{PartNumber: 1, ETag: part.ETag}}
	cond := PutCondition{Checksum: ObjectChecksum{Algorithm: "crc32", Value: "AAAAAA=="}}

	var refused *ObjectError
	if _, err := s.CompleteMultipartUploadIf(ctx, "b", "k", upload.UploadID, parts, cond); !errors.As(err, &refused) || refused.Code != errCodeBadDigest {
		t.Fatalf("a wrong checksum: %v, want BadDigest", err)
	}

	sum := crc32.ChecksumIEEE([]byte("data"))
	cond.Checksum.Value = base64.StdEncoding.EncodeToString(binary.BigEndian.AppendUint32(nil, sum))

	if _, err := s.CompleteMultipartUploadIf(ctx, "b", "k", upload.UploadID, parts, cond); err != nil {
		t.Errorf("the checksum of the data: %v", err)
	}
}

// assertRestored checks what TestMemoryStorage_StateSurvivesRestart stored.
func assertRestored(t *testing.T, s *MemoryStorage, first, second string) {
	t.Helper()

	ctx := t.Context()

	got, err := s.GetObject(ctx, "plain", "assembled")
	assertBody(t, got, err, "uploaded part")

	got, err = s.GetObject(ctx, "versioned", "k")
	assertBody(t, got, err, "second body")

	if err == nil && got.CacheControl != "max-age=60" {
		t.Errorf("Cache-Control = %q, want max-age=60", got.CacheControl)
	}

	got, err = s.GetObjectVersion(ctx, "versioned", "k", first)
	assertBody(t, got, err, "first body")

	// A version ID is never handed out twice.
	if third := putBody(t, s, "versioned", "k", "third body", nil); third.VersionID == "" || third.VersionID == first || third.VersionID == second {
		t.Errorf("new version ID = %q after %q and %q", third.VersionID, first, second)
	}

	if tags, err := s.GetBucketTagging(ctx, "versioned"); err != nil || tags["team"] != "platform" {
		t.Errorf("bucket tags = %v, %v", tags, err)
	}

	if queues := s.GetQueueConfigurations(ctx, "versioned"); len(queues) != 1 || queues[0].ID != "kept" {
		t.Errorf("queue configurations = %v", queues)
	}

	// A bucket that was loaded takes new uploads.
	if _, err := s.CreateMultipartUpload(ctx, "plain", "new", nil); err != nil {
		t.Errorf("CreateMultipartUpload: %v", err)
	}
}

func TestMemoryStorage_LegacyInlineBodyMigrates(t *testing.T) {
	dir := t.TempDir()

	// A snapshot written by an older kumo: the body is inline base64 ("hello"
	// == aGVsbG8=) and there is no bodyRef and no blob directory.
	legacy := `{"buckets":{"b":{"name":"b","creationDate":"2020-01-01T00:00:00Z",` +
		`"objects":{"k":{"Key":"k","Body":"aGVsbG8=","ETag":"\"x\"","Size":5}},"versions":{}}}}`
	if err := os.WriteFile(filepath.Join(dir, snapshotFile), []byte(legacy), 0o600); err != nil {
		t.Fatalf("write legacy snapshot: %v", err)
	}

	s := reload(t, dir)

	got, err := s.GetObject(t.Context(), "b", "k")
	assertBody(t, got, err, "hello")

	// The next save moves the body to a blob, from which it loads again.
	if err := s.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	got, err = reload(t, dir).GetObject(t.Context(), "b", "k")
	assertBody(t, got, err, "hello")
}

// A snapshot written by an older kumo does not list the objects stored before
// versioning was enabled; loading it keeps them as the null version.
func TestMemoryStorage_LegacyUnlistedObjectBecomesNullVersion(t *testing.T) {
	dir := t.TempDir()
	legacy := `{"buckets":{"b":{"name":"b","versioningStatus":"Enabled",` +
		`"objects":{"k":{"Key":"k","Body":"aGVsbG8=","ETag":"\"x\"","Size":5}},"versions":{}}}}`

	if err := os.WriteFile(filepath.Join(dir, snapshotFile), []byte(legacy), 0o600); err != nil {
		t.Fatalf("write legacy snapshot: %v", err)
	}

	s := reload(t, dir)
	putBody(t, s, "b", "k", "after", nil)

	got, err := s.GetObjectVersion(t.Context(), "b", "k", VersionIDNull)
	assertBody(t, got, err, "hello")
}

// objectRef names an object by bucket and key.
type objectRef struct {
	bucket string
	key    string
}

// TestMemoryStorage_KeysNeverBecomeFilePaths pins that object keys and bucket
// names never reach the filesystem with a data dir set: bodies are stored
// under their content hash and keys live only inside the snapshot. Keys with
// ".." and empty segments are put, assembled by multipart upload and copied
// with CopyObject; afterwards root holds nothing but the snapshot and
// hash-named blobs, and every object reads back, also after a reload.
func TestMemoryStorage_KeysNeverBecomeFilePaths(t *testing.T) {
	root := t.TempDir()
	// Nested so deep that the ".." segments below, joined under the data dir
	// or a bucket directory, would still land inside root.
	dataDir := filepath.Join(root, "1", "2", "3", "4", "5", "6", "7", "data")

	s := NewMemoryStorage(WithDataDir(dataDir))

	want := writeTraversalKeys(t, s, []string{
		"a/../secret",
		"../../x",
		"a//b/../../../c",
		"/../../../../../../escape",
		"dir/../../",
	})

	if err := s.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	wantBlobs := make(map[string]bool, len(want))
	for _, body := range want {
		wantBlobs[bodyRefOf([]byte(body))] = true
	}

	if got := dataDirBlobs(t, root, dataDir); !maps.Equal(got, wantBlobs) {
		t.Errorf("blobs = %v, want the content hashes %v", got, wantBlobs)
	}

	assertObjectBodies(t, s, want)
	assertObjectBodies(t, NewMemoryStorage(WithDataDir(dataDir)), want)
}

// writeTraversalKeys stores every key three ways: PutObject into one bucket,
// a multipart upload (one uploaded part, one part copied from the put
// object) into another, and CopyObject from the put object into a bucket
// whose name holds ".." segments. It returns the body each object must have.
func writeTraversalKeys(t *testing.T, s *MemoryStorage, keys []string) map[objectRef]string {
	t.Helper()

	const (
		putBucket       = "put"
		multipartBucket = "multipart"
		copyBucket      = "../../copies"
	)

	ctx := t.Context()
	svc := New(s)

	for _, b := range []string{putBucket, multipartBucket, copyBucket} {
		if err := s.CreateBucket(ctx, b); err != nil {
			t.Fatalf("create bucket %q: %v", b, err)
		}
	}

	want := make(map[objectRef]string, 3*len(keys))

	for _, key := range keys {
		body, firstPart := "put body of "+key, "first part of "+key+strings.Repeat(".", minPartSize)

		putBody(t, s, putBucket, key, body, nil)
		completeUploadWithCopiedPart(t, s, objectRef{multipartBucket, key}, firstPart, objectRef{putBucket, key})
		copyObjectWithHandler(t, svc, objectRef{copyBucket, key}, objectRef{putBucket, key})

		want[objectRef{putBucket, key}] = body
		want[objectRef{multipartBucket, key}] = firstPart + body
		want[objectRef{copyBucket, key}] = body
	}

	return want
}

// completeUploadWithCopiedPart creates dst by multipart upload from an
// uploaded first part and a second part copied from src.
func completeUploadWithCopiedPart(t *testing.T, s *MemoryStorage, dst objectRef, firstPart string, src objectRef) {
	t.Helper()

	ctx := t.Context()

	upload, err := s.CreateMultipartUpload(ctx, dst.bucket, dst.key, nil)
	if err != nil {
		t.Fatalf("create multipart upload %q: %v", dst.key, err)
	}

	uploaded, err := s.UploadPart(ctx, dst.bucket, dst.key, upload.UploadID, 1, strings.NewReader(firstPart))
	if err != nil {
		t.Fatalf("upload part %q: %v", dst.key, err)
	}

	copied, err := s.UploadPartCopy(ctx, dst.bucket, dst.key, upload.UploadID, 2, src.bucket, src.key, "", nil)
	if err != nil {
		t.Fatalf("upload part copy %q: %v", dst.key, err)
	}

	parts := []PartRequest{{PartNumber: 1, ETag: uploaded.ETag}, {PartNumber: 2, ETag: copied.ETag}}
	if _, err := s.CompleteMultipartUpload(ctx, dst.bucket, dst.key, upload.UploadID, parts); err != nil {
		t.Fatalf("complete multipart upload %q: %v", dst.key, err)
	}
}

// copyObjectWithHandler copies src to dst through the CopyObject handler, the
// way PUT /{bucket}/{key...} with X-Amz-Copy-Source is served.
func copyObjectWithHandler(t *testing.T, svc *Service, dst, src objectRef) {
	t.Helper()

	req := httptest.NewRequestWithContext(t.Context(), http.MethodPut, "/", http.NoBody)
	req.SetPathValue("bucket", dst.bucket)
	req.SetPathValue("key", dst.key)
	req.Header.Set("X-Amz-Copy-Source", src.bucket+"/"+src.key)

	rec := httptest.NewRecorder()
	svc.CopyObject(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("copy %q: status %d: %s", dst.key, rec.Code, rec.Body.String())
	}
}

// dataDirBlobs walks root and returns the blob file names in dataDir's
// objects directory. Any other entry under root, apart from dataDir, its
// ancestors and the snapshot, is reported as an error.
func dataDirBlobs(t *testing.T, root, dataDir string) map[string]bool {
	t.Helper()

	allowed := map[string]bool{filepath.Join(dataDir, snapshotFile): true}

	for dir := dataDir; ; dir = filepath.Dir(dir) {
		allowed[dir] = true

		if dir == root {
			break
		}
	}

	objects := filepath.Join(dataDir, objectsDir)
	allowed[objects] = true
	blobName := regexp.MustCompile(`^[0-9a-f]{64}$`)
	blobs := make(map[string]bool)

	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return err
		case allowed[p]:
		case filepath.Dir(p) == objects && d.Type().IsRegular() && blobName.MatchString(d.Name()):
			blobs[d.Name()] = true
		default:
			t.Errorf("unexpected entry %s", p)
		}

		return nil
	})
	if err != nil {
		t.Fatalf("walk %s: %v", root, err)
	}

	return blobs
}

// assertObjectBodies checks that every object in want reads back from s with
// its body.
func assertObjectBodies(t *testing.T, s *MemoryStorage, want map[objectRef]string) {
	t.Helper()

	for ref, body := range want {
		obj, err := s.GetObject(t.Context(), ref.bucket, ref.key)
		if err != nil {
			t.Errorf("get %s/%s: %v", ref.bucket, ref.key, err)

			continue
		}

		if string(obj.Body) != body {
			t.Errorf("get %s/%s body = %q, want %q", ref.bucket, ref.key, obj.Body, body)
		}
	}
}
