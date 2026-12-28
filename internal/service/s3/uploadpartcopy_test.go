package s3

import "testing"

// UploadPartCopy takes only a range with both ends, unlike GetObject.
func TestParseCopySourceRange(t *testing.T) {
	t.Parallel()

	if got, err := parseCopySourceRange(""); got != nil || err != nil {
		t.Errorf("parseCopySourceRange(\"\") = %v, %v, want the whole object", got, err)
	}

	if got, err := parseCopySourceRange("bytes=100-199"); err != nil || got == nil || got.Start != 100 || got.End != 199 {
		t.Errorf("parseCopySourceRange(bytes=100-199) = %v, %v", got, err)
	}

	for _, header := range []string{"bytes=-99", "bytes=100-", "bytes=200-100", "items=0-99"} {
		if got, err := parseCopySourceRange(header); err == nil {
			t.Errorf("parseCopySourceRange(%q) = %v, want an error", header, got)
		}
	}
}
