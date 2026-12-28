package s3

import (
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
)

const (
	// uploadChecksumKey and uploadTaggingKey hold in the metadata of an upload
	// the checksum algorithm and the x-amz-tagging it declared. No request
	// header names them as user metadata, as a header name cannot contain ':'.
	uploadChecksumKey = ":checksum-algorithm"
	uploadTaggingKey  = ":tagging"

	checksumAlgorithmHeader = "X-Amz-Checksum-Algorithm"

	algorithmCRC64NVME = "crc64nvme"

	msgPartNotFound = "One or more of the specified parts could not be found"
)

// ObjectChecksum is the checksum a client declares of the object a multipart
// upload is to become. The zero value declares none.
type ObjectChecksum struct {
	// Algorithm is a key of checksums.
	Algorithm string
	// Value is the digest in base64, followed by "-" and the number of parts
	// where the client says it is composite.
	Value string
}

// completionChecksum returns the checksum the headers of a
// CompleteMultipartUpload request declare of the object. The xxHash ones are
// accepted unchecked.
func completionChecksum(header http.Header) (ObjectChecksum, error) {
	var declared []string

	for name := range header {
		algorithm, ok := strings.CutPrefix(strings.ToLower(name), checksumHeaderPrefix)
		if ok && (checksums[algorithm] != nil || slices.Contains(uncheckedChecksums, algorithm)) {
			declared = append(declared, algorithm)
		}
	}

	switch {
	case len(declared) > 1:
		return ObjectChecksum{}, &ObjectError{Code: errCodeInvalidRequest, Message: msgMultipleChecksums}
	case len(declared) == 0 || checksums[declared[0]] == nil:
		return ObjectChecksum{}, nil
	}

	name := checksumHeaderPrefix + declared[0]
	value := header.Get(name)

	digestPart, _, _ := strings.Cut(value, "-")
	if !isDigest(digestPart, checksums[declared[0]]().Size()) {
		return ObjectChecksum{}, &ObjectError{Code: errCodeInvalidRequest, Message: "Value for " + name + " header is invalid."}
	}

	return ObjectChecksum{Algorithm: declared[0], Value: value}, nil
}

// readCompleteRequest reads a CompleteMultipartUpload request. Its
// x-amz-checksum- headers are of the object and not of its body, so only the
// Content-MD5 is held against the latter.
func readCompleteRequest(r *http.Request) (*CompleteMultipartUploadRequest, ObjectChecksum, error) {
	ofBody := http.Header{}
	if value := r.Header.Get(contentMD5Header); value != "" {
		ofBody.Set(contentMD5Header, value)
	}

	digests, err := declaredDigests(ofBody)
	if err != nil {
		return nil, ObjectChecksum{}, err
	}

	var req CompleteMultipartUploadRequest
	if err := decodeDocument(&digestedBody{data: uploadBody(r), digests: digests}, &req); err != nil {
		return nil, ObjectChecksum{}, err
	}

	object, err := completionChecksum(r.Header)

	return &req, object, err
}

// multipartMetadata returns what a CreateMultipartUpload request says of the
// object the upload is to become.
func multipartMetadata(header http.Header) (map[string]string, error) {
	metadata, err := extractObjectMetadata(header)
	if err != nil {
		return nil, err
	}

	if algorithm := header.Get(checksumAlgorithmHeader); algorithm != "" {
		metadata[uploadChecksumKey] = strings.ToLower(algorithm)
	}

	if tags := header.Get(taggingHeader); tags != "" {
		metadata[uploadTaggingKey] = tags
	}

	return metadata, nil
}

// checkCompletion holds the parts of an upload to the checksums the request
// completing it declares, of each part it names and of the object. requested
// and parts correspond one to one.
func (s *MemoryStorage) checkCompletion(upload *MultipartUpload, requested []PartRequest, parts []*Part, object ObjectChecksum) error {
	for i, part := range parts {
		if err := s.checkPart(upload.UploadID, part, requested[i].Other); err != nil {
			return err
		}
	}

	return s.checkObjectChecksum(upload.Metadata[uploadChecksumKey], parts, object)
}

// checkPart holds a part to the Checksum* elements naming it.
func (s *MemoryStorage) checkPart(uploadID string, part *Part, elements []PartElement) error {
	for _, element := range elements {
		name, ok := strings.CutPrefix(element.XMLName.Local, "Checksum")
		if !ok || checksums[strings.ToLower(name)] == nil {
			continue
		}

		sum, err := s.digestParts(strings.ToLower(name), part)
		if err != nil {
			return err
		}

		if element.Value != base64.StdEncoding.EncodeToString(sum) {
			return &MultipartError{Code: errCodeInvalidPart, Message: msgPartNotFound, UploadID: uploadID}
		}
	}

	return nil
}

// checkObjectChecksum holds the parts of an upload, which declared the
// algorithm declared or none, to the checksum of the object.
func (s *MemoryStorage) checkObjectChecksum(declared string, parts []*Part, object ObjectChecksum) error {
	switch {
	case object.Algorithm == "":
		return nil
	case declared == "" && (object.Algorithm == "md5" || object.Algorithm == "sha512"):
		return &ObjectError{Code: errCodeInvalidRequest, Message: "The checksum algorithm must be specified in CreateMultipartUpload."}
	case declared == "" && object.Algorithm != algorithmCRC64NVME:
		// S3 accepts these without validating them.
		return nil
	}

	matches, err := s.matchesObjectChecksum(parts, object)
	if err != nil || matches {
		return err
	}

	return &ObjectError{Code: errCodeBadDigest, Message: "The " + strings.ToUpper(object.Algorithm) + " you specified did not match the calculated checksum."}
}

// matchesObjectChecksum reports whether object is a checksum of parts: the
// composite one, of the digests of the parts, or for a CRC the one of the whole
// data. CRC-64/NVME has only the latter.
func (s *MemoryStorage) matchesObjectChecksum(parts []*Part, object ObjectChecksum) (bool, error) {
	if strings.HasPrefix(object.Algorithm, "crc") {
		whole, err := s.digestParts(object.Algorithm, parts...)
		if err != nil || object.Value == base64.StdEncoding.EncodeToString(whole) {
			return err == nil, err
		}
	}

	if object.Algorithm == algorithmCRC64NVME {
		return false, nil
	}

	composite := checksums[object.Algorithm]()

	for _, part := range parts {
		sum, err := s.digestParts(object.Algorithm, part)
		if err != nil {
			return false, err
		}

		_, _ = composite.Write(sum)
	}

	value := base64.StdEncoding.EncodeToString(composite.Sum(nil))

	return object.Value == value || object.Value == value+"-"+strconv.Itoa(len(parts)), nil
}

// digestParts returns the digest of the data of parts, one after the other.
func (s *MemoryStorage) digestParts(algorithm string, parts ...*Part) ([]byte, error) {
	sum := checksums[algorithm]()

	if s.dataDir == "" {
		for _, part := range parts {
			_, _ = sum.Write(part.Body)
		}

		return sum.Sum(nil), nil
	}

	refs := make([]string, 0, len(parts))
	for _, part := range parts {
		refs = append(refs, part.BodyRef)
	}

	reader := &blobSequenceReader{dataDir: s.dataDir, refs: refs}
	_, copyErr := io.Copy(sum, reader)

	if err := errors.Join(copyErr, reader.Close()); err != nil {
		return nil, fmt.Errorf("digest multipart parts: %w", err)
	}

	return sum.Sum(nil), nil
}
