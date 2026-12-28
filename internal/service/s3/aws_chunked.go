package s3

import (
	"bufio"
	"errors"
	"io"
	"net/http"
	"net/http/httputil"
	"net/textproto"
	"strconv"
	"strings"
)

const (
	// streamingPayloadPrefix starts every x-amz-content-sha256 value that
	// announces an aws-chunked body.
	streamingPayloadPrefix = "STREAMING-"

	errCodeIncompleteBody = "IncompleteBody"
)

// uploadBody returns the data an upload carries, without the aws-chunked framing
// some SDKs send it in.
//
// Reading a framed body fails with an *ObjectError of IncompleteBody when the
// framing is malformed or cut off, or the data is not as long as
// x-amz-decoded-content-length announces. The chunk signatures are not
// verified; checkedBody verifies the trailing checksum.
func uploadBody(r *http.Request) io.Reader {
	if !strings.HasPrefix(r.Header.Get("X-Amz-Content-Sha256"), streamingPayloadPrefix) {
		return r.Body
	}

	// The framing is the one of HTTP chunked encoding, with the signature of a
	// chunk as its extension and the checksum as the trailer. The chunked reader
	// reads through rest, which leaves the trailer in it.
	rest := bufio.NewReader(r.Body)

	return &chunkedBody{data: httputil.NewChunkedReader(rest), rest: rest, length: r.Header.Get("X-Amz-Decoded-Content-Length")}
}

// chunkedBody reads the data of an aws-chunked body and checks that all of it
// arrived.
type chunkedBody struct {
	data io.Reader
	// length is the announced length of the data, empty when the request does
	// not announce one.
	length string
	read   int64
	// rest holds what follows the last chunk, and trailer what was read of it
	// once all the data arrived.
	rest    *bufio.Reader
	trailer textproto.MIMEHeader
}

// Read implements io.Reader.
func (b *chunkedBody) Read(p []byte) (int, error) {
	n, err := b.data.Read(p)
	b.read += int64(n)

	switch {
	case err == nil:
		return n, nil
	case errors.Is(err, io.EOF) && (b.length == "" || b.length == strconv.FormatInt(b.read, 10)):
		if b.trailer == nil {
			// A body without the closing line of its trailer is complete: what
			// was read of the trailer is kept.
			b.trailer, _ = textproto.NewReader(b.rest).ReadMIMEHeader()
		}

		return n, io.EOF
	default:
		return n, &ObjectError{Code: errCodeIncompleteBody, Message: "You did not provide the number of bytes specified by the Content-Length HTTP header"}
	}
}
