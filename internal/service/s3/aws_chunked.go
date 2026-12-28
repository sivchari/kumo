package s3

import (
	"io"
	"net/http"
	"net/http/httputil"
	"strings"
)

// streamingPayloadPrefix starts every x-amz-content-sha256 value that announces
// an aws-chunked body.
const streamingPayloadPrefix = "STREAMING-"

// uploadBody returns the data an upload carries, without the aws-chunked framing
// some SDKs send it in.
//
// Neither the chunk signatures nor the trailing checksum are verified.
func uploadBody(r *http.Request) io.Reader {
	if !strings.HasPrefix(r.Header.Get("X-Amz-Content-Sha256"), streamingPayloadPrefix) {
		return r.Body
	}

	// The framing is the one of HTTP chunked encoding, with the signature of a
	// chunk as its extension and the checksum as the trailer.
	return httputil.NewChunkedReader(r.Body)
}
