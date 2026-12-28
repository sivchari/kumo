package cloudwatchlogs

import (
	"bytes"
	"compress/gzip"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestReadCompressibleRequest_Body(t *testing.T) {
	t.Parallel()

	const body = `{"logGroupName":"g"}`

	var compressed bytes.Buffer

	zw := gzip.NewWriter(&compressed)
	if _, err := zw.Write([]byte(body)); err != nil {
		t.Fatalf("failed to compress: %v", err)
	}

	if err := zw.Close(); err != nil {
		t.Fatalf("failed to compress: %v", err)
	}

	tests := []struct {
		name     string
		encoding string
		body     string
		wantErr  bool
	}{
		{name: "plain", body: body},
		{name: "compressed", encoding: encodingGzip, body: compressed.String()},
		{name: "not compressed despite the header", encoding: encodingGzip, body: body, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", strings.NewReader(tt.body))
			if tt.encoding != "" {
				r.Header.Set("Content-Encoding", tt.encoding)
			}

			var req PutLogEventsRequest

			err := readCompressibleRequest(r, &req)
			if (err != nil) != tt.wantErr {
				t.Fatalf("readCompressibleRequest() error = %v, wantErr %t", err, tt.wantErr)
			}

			if !tt.wantErr && req.LogGroupName != "g" {
				t.Errorf("LogGroupName = %q, want %q", req.LogGroupName, "g")
			}
		})
	}
}
