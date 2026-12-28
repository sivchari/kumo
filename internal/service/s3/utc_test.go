package s3

import (
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"
)

var xmlTimePattern = regexp.MustCompile(`<(?:CreationDate|LastModified|Initiated)>([^<]+)<`)

const zoneBucket, zoneKey = "zone", "a.txt"

// newZoneFixture returns a versioned bucket with an object, a delete marker
// and a multipart upload of one part, and the ID of that upload.
func newZoneFixture(t *testing.T) (*Service, string) {
	t.Helper()

	store := NewMemoryStorage()
	ctx := t.Context()

	if err := store.CreateBucket(ctx, zoneBucket); err != nil {
		t.Fatalf("CreateBucket: %v", err)
	}

	if err := store.PutBucketVersioning(ctx, zoneBucket, "Enabled"); err != nil {
		t.Fatalf("PutBucketVersioning: %v", err)
	}

	for _, name := range []string{zoneKey, "deleted"} {
		if _, err := store.PutObject(ctx, zoneBucket, name, strings.NewReader("x"), nil); err != nil {
			t.Fatalf("PutObject: %v", err)
		}
	}

	if _, err := store.DeleteObject(ctx, zoneBucket, "deleted"); err != nil {
		t.Fatalf("DeleteObject: %v", err)
	}

	upload, err := store.CreateMultipartUpload(ctx, zoneBucket, zoneKey, nil)
	if err != nil {
		t.Fatalf("CreateMultipartUpload: %v", err)
	}

	if _, err := store.UploadPart(ctx, zoneBucket, zoneKey, upload.UploadID, 1, strings.NewReader("x")); err != nil {
		t.Fatalf("UploadPart: %v", err)
	}

	return New(store), upload.UploadID
}

// The times of the responses end in Z, so they have to be UTC wherever kumo
// runs. Not parallel: it changes the local time zone.
func TestResponseTimesAreUTC(t *testing.T) {
	local := time.Local
	time.Local = time.FixedZone("test", 9*60*60)

	t.Cleanup(func() { time.Local = local })

	svc, uploadID := newZoneFixture(t)

	tests := []struct {
		name       string
		handler    http.HandlerFunc
		target     string
		key        string
		copySource string
		times      int
	}{
		{name: "ListBuckets", handler: svc.ListBuckets, target: "/", times: 1},
		{name: "ListObjectsV2", handler: svc.ListObjects, target: "/zone?list-type=2", times: 1},
		{name: "ListObjects", handler: svc.ListObjectsV1, target: "/zone", times: 1},
		{name: "CopyObject", handler: svc.CopyObject, target: "/zone/b.txt", key: "b.txt", copySource: "/zone/a.txt", times: 1},
		// a.txt, b.txt, deleted and its delete marker.
		{name: "ListObjectVersions", handler: svc.ListObjectVersions, target: "/zone?versions", times: 4},
		{name: "ListMultipartUploads", handler: svc.ListMultipartUploads, target: "/zone?uploads", times: 1},
		{name: "ListParts", handler: svc.ListParts, target: "/zone/a.txt?uploadId=" + uploadID, key: zoneKey, times: 1},
	}

	for _, tt := range tests {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, tt.target, http.NoBody)
		req.SetPathValue("bucket", zoneBucket)
		req.SetPathValue("key", tt.key)

		if tt.copySource != "" {
			req.Header.Set("X-Amz-Copy-Source", tt.copySource)
		}

		rec := httptest.NewRecorder()
		tt.handler(rec, req)

		found := xmlTimePattern.FindAllStringSubmatch(rec.Body.String(), -1)
		if len(found) < tt.times {
			t.Fatalf("%s: %d times in %s, want at least %d", tt.name, len(found), rec.Body, tt.times)
		}

		for _, match := range found {
			parsed, err := time.Parse(timeFormatISO, match[1])
			if err != nil || time.Since(parsed).Abs() > time.Minute {
				t.Errorf("%s: time %s is not now in UTC (%v)", tt.name, match[1], err)
			}
		}
	}
}
