package s3

import "testing"

// TestParseCopySource covers the forms of x-amz-copy-source that S3 accepts.
func TestParseCopySource(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		source               string
		bucket, key, version string
	}{
		{"/b/key.txt", "b", "key.txt", ""},
		{"b%2Fpath%2Fto%2Fkey.txt", "b", "path/to/key.txt", ""},
		{"b/file+name.txt", "b", "file+name.txt", ""}, // "+" is not a space
		{"b/key.txt?versionId=v1", "b", "key.txt", "v1"},
		{"b", "", "", ""},
	} {
		bucket, key, version := parseCopySource(tc.source)
		if bucket != tc.bucket || key != tc.key || version != tc.version {
			t.Errorf("parseCopySource(%q) = %q, %q, %q, want %q, %q, %q",
				tc.source, bucket, key, version, tc.bucket, tc.key, tc.version)
		}
	}
}
