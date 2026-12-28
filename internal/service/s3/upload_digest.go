package s3

import (
	"crypto"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"encoding/xml"
	"errors"
	"fmt"
	"hash"
	"hash/crc32"
	"hash/crc64"
	"io"
	"net/http"
	"strings"
)

const (
	errCodeBadDigest        = "BadDigest"
	errCodeInvalidDigest    = "InvalidDigest"
	errCodeInvalidRequest   = "InvalidRequest"
	errCodeMalformedTrailer = "MalformedTrailerError"

	contentMD5Header     = "Content-MD5"
	checksumHeaderPrefix = "x-amz-checksum-"
	msgMultipleChecksums = "Expecting a single x-amz-checksum- header. Multiple checksum Types are not allowed."

	// crc64NVME is the polynomial of CRC-64/NVME, bit-reversed as hash/crc64
	// takes it.
	crc64NVME = 0x9a6c9329ac4bc9b5
)

// checksums are the x-amz-checksum- algorithms kumo verifies. It knows the
// xxHash ones by name only and accepts their values unchecked.
//
// S3 defines MD5 and SHA-1 as integrity checks; they guard no secret here. They
// come from the crypto registry, where net/http has them linked in.
var checksums = map[string]func() hash.Hash{
	"crc32":     func() hash.Hash { return crc32.NewIEEE() },
	"crc32c":    func() hash.Hash { return crc32.New(crc32.MakeTable(crc32.Castagnoli)) },
	"crc64nvme": func() hash.Hash { return crc64.New(crc64.MakeTable(crc64NVME)) },
	"md5":       crypto.MD5.New,
	"sha1":      crypto.SHA1.New,
	"sha256":    sha256.New,
	"sha512":    sha512.New,
}

var uncheckedChecksums = []string{"xxhash3", "xxhash64", "xxhash128"}

// digest is a digest a request declares over the data it uploads.
type digest struct {
	// header names it: Content-MD5, or an x-amz-checksum- header.
	header string
	sum    hash.Hash
	// want is the declared value in base64, empty when the trailer of the body
	// carries it.
	want string
}

// checkedBody is uploadBody, held to the digests the request declares: reading
// it to the end fails with an *ObjectError when the data does not have one of
// them, so that nothing is stored. A declaration that cannot be checked at all
// fails at once.
func checkedBody(r *http.Request) (io.Reader, error) {
	digests, err := declaredDigests(r.Header)
	if err != nil {
		return nil, err
	}

	body := uploadBody(r)
	if len(digests) == 0 {
		return body, nil
	}

	return &digestedBody{data: body, digests: digests}, nil
}

// declaredDigests reads the digests of a request from its headers.
func declaredDigests(header http.Header) ([]digest, error) {
	var digests []digest

	if value := header.Get(contentMD5Header); value != "" {
		sum := crypto.MD5.New()
		if !isDigest(value, sum.Size()) {
			return nil, &ObjectError{Code: errCodeInvalidDigest, Message: "The Content-MD5 you specified was invalid."}
		}

		digests = append(digests, digest{header: contentMD5Header, sum: sum, want: value})
	}

	checksum, ok, err := declaredChecksum(header)
	if err != nil {
		return nil, err
	}

	if ok {
		digests = append(digests, checksum)
	}

	return digests, nil
}

// declaredChecksum returns the checksum of an x-amz-checksum- header, or of the
// one x-amz-trailer announces. S3 takes one per request.
func declaredChecksum(header http.Header) (checksum digest, ok bool, err error) {
	trailer := strings.ToLower(header.Get("X-Amz-Trailer"))

	var names []string

	for algorithm := range checksums {
		if header.Get(checksumHeaderPrefix+algorithm) != "" || trailer == checksumHeaderPrefix+algorithm {
			names = append(names, algorithm)
		}
	}

	others := 0

	for _, algorithm := range uncheckedChecksums {
		if header.Get(checksumHeaderPrefix+algorithm) != "" {
			others++
		}
	}

	switch {
	case len(names)+others > 1:
		return digest{}, false, &ObjectError{Code: errCodeInvalidRequest, Message: msgMultipleChecksums}
	case len(names) == 0:
		return digest{}, false, nil
	}

	name := checksumHeaderPrefix + names[0]
	checksum = digest{header: name, sum: checksums[names[0]](), want: header.Get(name)}

	if checksum.want != "" && !isDigest(checksum.want, checksum.sum.Size()) {
		return digest{}, false, &ObjectError{Code: errCodeInvalidRequest, Message: "Value for " + name + " header is invalid."}
	}

	return checksum, true, nil
}

// isDigest reports whether value is size bytes in base64.
func isDigest(value string, size int) bool {
	decoded, err := base64.StdEncoding.DecodeString(value)

	return err == nil && len(decoded) == size
}

// decodeDocument reads body to its end, so that the digests declared over it
// are checked, and decodes the XML document in it into v.
func decodeDocument(body io.Reader, v any) error {
	document, err := io.ReadAll(body)
	if err != nil {
		return fmt.Errorf("read request body: %w", err)
	}

	if err := xml.Unmarshal(document, v); err != nil {
		return &ObjectError{Code: errCodeMalformedXML, Message: "The XML you provided was not well-formed"}
	}

	return nil
}

// digestedBody reads the data of an upload and checks its digests at the end.
type digestedBody struct {
	data    io.Reader
	digests []digest
}

// Read implements io.Reader.
func (b *digestedBody) Read(p []byte) (int, error) {
	n, err := b.data.Read(p)

	for _, d := range b.digests {
		_, _ = d.sum.Write(p[:n])
	}

	switch {
	case err == nil:
		return n, nil
	case !errors.Is(err, io.EOF):
		return n, fmt.Errorf("read upload: %w", err)
	}

	if failed := b.verify(); failed != nil {
		return n, failed
	}

	return n, io.EOF
}

func (b *digestedBody) verify() error {
	for _, d := range b.digests {
		want := d.want
		if chunked, ok := b.data.(*chunkedBody); ok && want == "" {
			want = chunked.trailer.Get(d.header)
		}

		switch {
		case want == "":
			return &ObjectError{Code: errCodeMalformedTrailer, Message: "The request contained trailing data that was not well-formed or did not conform to our published schema."}
		case want == base64.StdEncoding.EncodeToString(d.sum.Sum(nil)):
		case d.header == contentMD5Header:
			return &ObjectError{Code: errCodeBadDigest, Message: "The Content-MD5 you specified did not match what we received."}
		default:
			algorithm := strings.ToUpper(strings.TrimPrefix(d.header, checksumHeaderPrefix))

			return &ObjectError{Code: errCodeBadDigest, Message: "The " + algorithm + " you specified did not match the calculated checksum."}
		}
	}

	return nil
}
