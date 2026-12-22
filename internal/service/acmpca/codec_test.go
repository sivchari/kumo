package acmpca

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/fxamacker/cbor/v2"
)

func TestDecodeRequest_Blob(t *testing.T) {
	t.Parallel()

	raw, err := cbor.Marshal(map[string]any{"Csr": []byte("request")})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}

	tests := []struct {
		name     string
		protocol wireProtocol
		body     []byte
	}{
		{name: "CBOR byte string", protocol: protocolCBOR, body: raw},
		{name: "JSON base64 string", protocol: protocolJSON, body: []byte(`{"Csr":"cmVxdWVzdA=="}`)},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", bytes.NewReader(tt.body))

			var in IssueCertificateInput
			if err := decodeRequest(r, tt.protocol, &in); err != nil {
				t.Fatalf("decode: %v", err)
			}

			if string(in.Csr) != "request" {
				t.Errorf("Csr = %q", in.Csr)
			}
		})
	}
}

func TestDecodeRequest_InvalidBlob(t *testing.T) {
	t.Parallel()

	for _, body := range []string{`{"Csr":"not base64!"}`, `{"Csr":1}`, `{"Csr":`} {
		r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", bytes.NewReader([]byte(body)))

		var in IssueCertificateInput
		if err := decodeRequest(r, protocolJSON, &in); err == nil {
			t.Errorf("decoding %s succeeded", body)
		}
	}
}

func TestEncodeResponse_JSONTimestamp(t *testing.T) {
	t.Parallel()

	created := Timestamp(time.Unix(1700000000, 500000000))

	body, err := encodeResponse(protocolJSON, &DescribeCertificateAuthorityAuditReportOutput{CreatedAt: &created})
	if err != nil {
		t.Fatalf("encode: %v", err)
	}

	if want := `"CreatedAt":1700000000.5`; !bytes.Contains(body, []byte(want)) {
		t.Errorf("%s does not contain %s", body, want)
	}
}
