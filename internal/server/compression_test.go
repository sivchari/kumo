package server

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/fxamacker/cbor/v2"
)

const (
	testContentEncodingHeader = "Content-Encoding"

	protocolJSON  = "JSON"
	protocolQuery = "Query"
	protocolCBOR  = "CBOR"
)

func gzipped(t *testing.T, plain string) string {
	t.Helper()

	var compressed bytes.Buffer

	writer := gzip.NewWriter(&compressed)
	if _, err := writer.Write([]byte(plain)); err != nil {
		t.Fatalf("failed to compress: %v", err)
	}

	if err := writer.Close(); err != nil {
		t.Fatalf("failed to compress: %v", err)
	}

	return compressed.String()
}

func TestDecompressRequest_Body(t *testing.T) {
	t.Parallel()

	const plain = `{"a":"b"}`

	compressed := gzipped(t, plain)
	largest := strings.Repeat("a", maxDecompressedRequestBytes)

	tests := []struct {
		name         string
		encoding     string
		body         string
		want         string
		wantEncoding string
		wantRefused  *refusedBody
	}{
		{name: "plain", body: plain, want: plain},
		{name: "compressed", encoding: encodingGzip, body: compressed, want: plain},
		{name: "upper case encoding", encoding: "GZIP", body: compressed, want: plain},
		{name: "gzip after another encoding", encoding: "identity, gzip", body: compressed, want: plain, wantEncoding: "identity"},
		{name: "gzip before another encoding", encoding: "gzip, br", body: compressed, want: compressed, wantEncoding: "gzip, br"},
		{name: "other encoding", encoding: "br", body: compressed, want: compressed, wantEncoding: "br"},
		{name: "as large as the bound", encoding: encodingGzip, body: gzipped(t, largest), want: largest},
		{name: "over the bound", encoding: encodingGzip, body: gzipped(t, largest+"a"), wantRefused: oversizedBody},
		{name: "not compressed despite the header", encoding: encodingGzip, body: plain, wantRefused: brokenBody},
		{name: "cut short", encoding: encodingGzip, body: compressed[:len(compressed)-4], wantRefused: brokenBody},
		{name: "empty", encoding: encodingGzip, wantRefused: brokenBody},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", strings.NewReader(tt.body))
			if tt.encoding != "" {
				r.Header.Set(testContentEncodingHeader, tt.encoding)
			}

			refused := decompressRequest(r)
			if refused != tt.wantRefused {
				t.Fatalf("decompressRequest() = %+v, want %+v", refused, tt.wantRefused)
			}

			if refused != nil {
				return
			}

			got, err := io.ReadAll(r.Body)
			if err != nil {
				t.Fatalf("failed to read the body: %v", err)
			}

			encoding := r.Header.Get(testContentEncodingHeader)
			if string(got) != tt.want || r.ContentLength != int64(len(tt.want)) || encoding != tt.wantEncoding {
				t.Errorf("body of %d bytes, ContentLength %d, Content-Encoding %q; want %d bytes and %q",
					len(got), r.ContentLength, encoding, len(tt.want), tt.wantEncoding)
			}
		})
	}
}

// compressedDispatch sends a gzip request body through each protocol's
// dispatcher and returns what the service behind it read, if it was reached.
func compressedDispatch(t *testing.T, protocol, body string) (*httptest.ResponseRecorder, string) {
	t.Helper()

	var read string

	record := func(r *http.Request) {
		got, err := io.ReadAll(r.Body)
		if err != nil {
			t.Fatalf("failed to read the body: %v", err)
		}

		read = string(got)
	}

	path, header := "/", http.Header{}

	var dispatcher http.Handler

	switch protocol {
	case protocolJSON:
		d := NewJSONProtocolDispatcher()
		d.Register("Test", func(_ http.ResponseWriter, r *http.Request) { record(r) })

		header.Set("X-Amz-Target", "Test.Do")

		dispatcher = d
	case protocolQuery:
		d := NewQueryProtocolDispatcher()
		d.RegisterAction("Do", "Test", "test", func(_ http.ResponseWriter, r *http.Request) { record(r) })

		header.Set("Content-Type", "application/x-www-form-urlencoded")

		dispatcher = d
	case protocolCBOR:
		d := NewCBORProtocolDispatcher()
		d.Register("Test", func(_ http.ResponseWriter, r *http.Request, _ string) { record(r) })

		path = "/service/Test/operation/Do"
		dispatcher = d
	}

	r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, path, strings.NewReader(body))
	r.Header = header
	r.Header.Set(testContentEncodingHeader, encodingGzip)

	w := httptest.NewRecorder()
	dispatcher.ServeHTTP(w, r)

	return w, read
}

func TestDispatchers_CompressedBody(t *testing.T) {
	t.Parallel()

	for protocol, plain := range map[string]struct{ sent, read string }{
		protocolJSON:  {sent: `{"Name":"a"}`, read: `{"Name":"a"}`},
		protocolQuery: {sent: "Action=Do&Name=a", read: `"Name":"a"`},
		protocolCBOR:  {sent: "\xa0", read: "\xa0"},
	} {
		t.Run(protocol, func(t *testing.T) {
			t.Parallel()

			w, read := compressedDispatch(t, protocol, gzipped(t, plain.sent))

			if w.Code != http.StatusOK || !strings.Contains(read, plain.read) {
				t.Errorf("status %d, the service read %q, want %q", w.Code, read, plain.read)
			}
		})
	}
}

func TestDispatchers_RefusedCompressedBody(t *testing.T) {
	t.Parallel()

	oversized := gzipped(t, strings.Repeat("a", maxDecompressedRequestBytes+1))

	// errorCode reads the error code in the shape of each protocol.
	errorCode := map[string]func(body []byte) string{
		protocolJSON: func(body []byte) string {
			_, rest, _ := strings.Cut(string(body), `"__type":"`)
			code, _, _ := strings.Cut(rest, `"`)

			return code
		},
		protocolQuery: func(body []byte) string {
			_, rest, _ := strings.Cut(string(body), "<Code>")
			code, _, _ := strings.Cut(rest, "</Code>")

			return code
		},
		protocolCBOR: func(body []byte) string {
			var decoded map[string]string
			if err := cbor.Unmarshal(body, &decoded); err != nil {
				return strconv.Quote(string(body))
			}

			return decoded[errFieldType]
		},
	}

	for protocol, code := range errorCode {
		t.Run(protocol, func(t *testing.T) {
			t.Parallel()

			broken := brokenBody.code
			if protocol == protocolQuery {
				broken = brokenBody.queryCode
			}

			for _, tt := range []struct {
				body     string
				status   int
				wantCode string
			}{
				{body: "not gzip", status: http.StatusBadRequest, wantCode: broken},
				{body: oversized, status: http.StatusRequestEntityTooLarge, wantCode: oversizedBody.code},
			} {
				w, read := compressedDispatch(t, protocol, tt.body)

				if w.Code != tt.status || code(w.Body.Bytes()) != tt.wantCode || read != "" {
					t.Errorf("status %d code %q, want %d %q; the service read %d bytes",
						w.Code, code(w.Body.Bytes()), tt.status, tt.wantCode, len(read))
				}
			}
		})
	}
}
