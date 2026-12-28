package s3

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const (
	signedChunks   = "STREAMING-AWS4-HMAC-SHA256-PAYLOAD"
	unsignedChunks = "STREAMING-UNSIGNED-PAYLOAD-TRAILER"
	chunkedData    = "hello"
	// framedData is chunkedData as one chunk and the last one.
	framedData = "5\r\nhello\r\n0\r\n\r\n"
)

var framingTests = []struct {
	name    string
	payload string
	length  string
	body    string
	want    string
	// incomplete is whether reading fails with IncompleteBody.
	incomplete bool
}{
	{
		name:    "signed chunks",
		payload: signedChunks,
		body:    "3;chunk-signature=abc\r\nhel\r\n2;chunk-signature=def\r\nlo\r\n0;chunk-signature=012\r\n\r\n",
		want:    chunkedData,
	},
	{
		name:    "trailing checksum",
		payload: unsignedChunks,
		body:    "5\r\nhello\r\n0\r\nx-amz-checksum-crc32:NhCmhg==\r\n\r\n",
		want:    chunkedData,
	},
	{name: "announced length", payload: unsignedChunks, length: "5", body: framedData, want: chunkedData},
	{name: "shorter than announced", payload: unsignedChunks, length: "6", body: framedData, want: chunkedData, incomplete: true},
	{name: "longer than announced", payload: unsignedChunks, length: "4", body: framedData, want: chunkedData, incomplete: true},
	{name: "cut off inside a chunk", payload: signedChunks, body: "5;chunk-signature=abc\r\nhe", want: "he", incomplete: true},
	{name: "cut off before the last chunk", payload: signedChunks, body: "5;chunk-signature=abc\r\nhello\r\n", want: chunkedData, incomplete: true},
	{name: "not a chunk size", payload: signedChunks, body: chunkedData, incomplete: true},
	{name: "plain body that looks like a chunk", payload: "UNSIGNED-PAYLOAD", body: framedData, want: framedData},
}

func TestUploadBody_Framing(t *testing.T) {
	t.Parallel()

	for _, tt := range framingTests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			r := httptest.NewRequestWithContext(t.Context(), http.MethodPut, "/bucket/key", strings.NewReader(tt.body))
			r.Header.Set("X-Amz-Content-Sha256", tt.payload)

			if tt.length != "" {
				r.Header.Set("X-Amz-Decoded-Content-Length", tt.length)
			}

			read, err := io.ReadAll(uploadBody(r))

			var objErr *ObjectError
			if incomplete := errors.As(err, &objErr) && objErr.Code == errCodeIncompleteBody; incomplete != tt.incomplete || (err != nil) != tt.incomplete {
				t.Fatalf("read error = %v, want IncompleteBody: %t", err, tt.incomplete)
			}

			if string(read) != tt.want {
				t.Errorf("data = %q, want %q", read, tt.want)
			}
		})
	}
}

func TestUpload_IncompleteBody(t *testing.T) {
	t.Parallel()

	const bucket, key = "bucket", "key"

	for name, dataDir := range map[string]bool{"in memory": false, "with a data directory": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			var opts []Option
			if dataDir {
				opts = append(opts, WithDataDir(t.TempDir()))
			}

			store := NewMemoryStorage(opts...)
			if err := store.CreateBucket(t.Context(), bucket); err != nil {
				t.Fatalf("CreateBucket: %v", err)
			}

			upload, err := store.CreateMultipartUpload(t.Context(), bucket, key, nil)
			if err != nil {
				t.Fatalf("CreateMultipartUpload: %v", err)
			}

			svc := New(store)
			// put sends a body whose last chunk is missing.
			put := func(handler http.HandlerFunc, target string) {
				t.Helper()

				r := httptest.NewRequestWithContext(t.Context(), http.MethodPut, target, strings.NewReader("5\r\nhello\r\n"))
				r.Header.Set("X-Amz-Content-Sha256", unsignedChunks)
				r.SetPathValue("bucket", bucket)
				r.SetPathValue("key", key)

				w := httptest.NewRecorder()
				handler(w, r)

				if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "<Code>IncompleteBody</Code>") {
					t.Errorf("%s: status %d, body %s, want a 400 IncompleteBody", target, w.Code, w.Body)
				}
			}

			put(svc.PutObject, "/bucket/key")
			put(svc.UploadPart, "/bucket/key?partNumber=1&uploadId="+upload.UploadID)

			if _, err := store.GetObject(t.Context(), bucket, key); err == nil {
				t.Error("GetObject found an object, want none stored")
			}

			parts, err := store.ListParts(t.Context(), bucket, key, upload.UploadID, 0)
			if err != nil || len(parts) != 0 {
				t.Errorf("ListParts = %v, %v, want no parts", parts, err)
			}
		})
	}
}
