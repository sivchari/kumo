package s3

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestUploadBody_Framing(t *testing.T) {
	t.Parallel()

	const (
		signed   = "STREAMING-AWS4-HMAC-SHA256-PAYLOAD"
		unsigned = "STREAMING-UNSIGNED-PAYLOAD-TRAILER"
		data     = "hello"
	)

	tests := []struct {
		name    string
		payload string
		body    string
		want    string
		wantErr error
	}{
		{
			name:    "signed chunks",
			payload: signed,
			body:    "3;chunk-signature=abc\r\nhel\r\n2;chunk-signature=def\r\nlo\r\n0;chunk-signature=012\r\n\r\n",
			want:    data,
		},
		{
			name:    "trailing checksum",
			payload: unsigned,
			body:    "5\r\nhello\r\n0\r\nx-amz-checksum-crc32:NhCmhg==\r\n\r\n",
			want:    data,
		},
		{
			name:    "cut off before the last chunk",
			payload: signed,
			body:    "5;chunk-signature=abc\r\nhe",
			want:    "he",
			wantErr: io.ErrUnexpectedEOF,
		},
		{
			name:    "plain body that looks like a chunk",
			payload: "UNSIGNED-PAYLOAD",
			body:    "5\r\nhello\r\n0\r\n\r\n",
			want:    "5\r\nhello\r\n0\r\n\r\n",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			r := httptest.NewRequestWithContext(t.Context(), http.MethodPut, "/bucket/key", strings.NewReader(tt.body))
			r.Header.Set("X-Amz-Content-Sha256", tt.payload)

			read, err := io.ReadAll(uploadBody(r))
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("read error = %v, want %v", err, tt.wantErr)
			}

			if string(read) != tt.want {
				t.Errorf("data = %q, want %q", read, tt.want)
			}
		})
	}
}
