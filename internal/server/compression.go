package server

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"strings"
)

// maxDecompressedRequestBytes bounds what a compressed request body may hold.
// DynamoDB's BatchWriteItem takes the largest request of the services behind
// these protocols, 16 MB; twice that leaves every real request room and keeps a
// small body from growing without limit.
const maxDecompressedRequestBytes = 32 << 20

const (
	encodingGzip          = "gzip"
	headerContentEncoding = "Content-Encoding"
)

// refusedBody is how the dispatchers answer a compressed body they cannot take.
type refusedBody struct {
	// code is the error code of the JSON and CBOR protocols, queryCode the one
	// of the Query protocol.
	code      string
	queryCode string
	message   string
	status    int
}

var (
	brokenBody = &refusedBody{
		code:      "SerializationException",
		queryCode: "InvalidParameterValue",
		message:   "The gzip request body cannot be decompressed",
		status:    http.StatusBadRequest,
	}
	oversizedBody = &refusedBody{
		code:      "RequestEntityTooLargeException",
		queryCode: "RequestEntityTooLargeException",
		message:   "The decompressed request body is too large",
		status:    http.StatusRequestEntityTooLarge,
	}
)

// decompressRequest replaces a gzip request body with what it holds, so that no
// service behind the JSON, Query and CBOR protocols has to know about
// compression. REST services do not go through it: for them the encoding is part
// of what is sent, as with an S3 object.
//
// Content-Encoding lists the encodings in the order they were applied, and the
// SDKs append gzip to what a request already has, so only the last one is undone.
func decompressRequest(r *http.Request) *refusedBody {
	encodings := strings.Join(r.Header.Values(headerContentEncoding), ",")
	rest, last := "", encodings

	if comma := strings.LastIndexByte(encodings, ','); comma >= 0 {
		rest, last = encodings[:comma], encodings[comma+1:]
	}

	if !strings.EqualFold(strings.TrimSpace(last), encodingGzip) {
		return nil
	}

	zr, err := gzip.NewReader(r.Body)
	if err != nil {
		return brokenBody
	}

	body, err := io.ReadAll(io.LimitReader(zr, maxDecompressedRequestBytes+1))
	if err != nil {
		return brokenBody
	}

	if len(body) > maxDecompressedRequestBytes {
		return oversizedBody
	}

	r.Body = io.NopCloser(bytes.NewReader(body))
	r.ContentLength = int64(len(body))

	if rest = strings.TrimSpace(rest); rest == "" {
		r.Header.Del(headerContentEncoding)
	} else {
		r.Header.Set(headerContentEncoding, rest)
	}

	return nil
}
