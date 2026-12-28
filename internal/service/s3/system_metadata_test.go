package s3

import (
	"net/http"
	"testing"
)

func TestSystemMetadataFromHeader_ContentEncoding(t *testing.T) {
	t.Parallel()

	const gzip = "gzip"

	tests := []struct {
		name  string
		lines []string
		want  string
	}{
		{name: "absent"},
		{name: "one coding", lines: []string{gzip}, want: gzip},
		{name: "several codings stay as sent", lines: []string{"gzip, br"}, want: "gzip, br"},
		{name: "only the framing", lines: []string{awsChunkedEncoding}},
		{name: "framing first", lines: []string{"aws-chunked, gzip"}, want: gzip},
		{name: "framing last", lines: []string{"gzip,AWS-Chunked"}, want: gzip},
		{name: "framing on its own line", lines: []string{gzip, awsChunkedEncoding}, want: gzip},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			header := make(http.Header)
			for _, line := range tt.lines {
				header.Add("Content-Encoding", line)
			}

			got, err := systemMetadataFromHeader(header)
			if err != nil {
				t.Fatalf("systemMetadataFromHeader() error = %v", err)
			}

			if got.ContentEncoding != tt.want {
				t.Errorf("ContentEncoding = %q, want %q", got.ContentEncoding, tt.want)
			}
		})
	}
}
