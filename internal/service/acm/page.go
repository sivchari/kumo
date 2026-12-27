package acm

import (
	"encoding/base64"
	"fmt"
	"maps"
	"slices"
	"strings"
)

const (
	// maxMaxItems is the largest MaxItems ListCertificates accepts.
	maxMaxItems = 1000
	// defaultMaxItems is the page size of a request that names none.
	defaultMaxItems = 100

	certificateTokenPrefix = "certificates:"

	errInvalidArgs = "InvalidArgsException"
)

// certificateKey orders the certificates, the newest first. It stays the same
// for as long as the certificate exists.
func certificateKey(cert *Certificate) string {
	return fmt.Sprintf("%020d/%s", ^uint64(cert.CreatedAt.UnixNano()), cert.CertificateArn)
}

// pageSize returns the page size a request names, or zero when it names none.
func pageSize(maxItems *int32) (int32, error) {
	if maxItems == nil {
		return 0, nil
	}

	if *maxItems < 1 || *maxItems > maxMaxItems {
		return 0, &Error{Code: errInvalidParameter, Message: fmt.Sprintf("MaxItems must be between 1 and %d", maxMaxItems)}
	}

	return *maxItems, nil
}

// certificatePage returns up to size of the certificates from where the token
// points, and the token of the following page, which is empty on the last one.
//
// A token names the certificate the page starts at, so it still works once that
// certificate is deleted.
func certificatePage(byKey map[string]*Certificate, size int32, token string) ([]*Certificate, string, error) {
	if size <= 0 {
		size = defaultMaxItems
	}

	keys := slices.Sorted(maps.Keys(byKey))
	start := 0

	if token != "" {
		data, err := base64.URLEncoding.DecodeString(token)

		from, ok := strings.CutPrefix(string(data), certificateTokenPrefix)
		if err != nil || !ok {
			return nil, "", &Error{Code: errInvalidArgs, Message: "Invalid NextToken"}
		}

		start, _ = slices.BinarySearch(keys, from)
	}

	end := min(start+int(size), len(keys))
	page := make([]*Certificate, 0, end-start)

	for _, key := range keys[start:end] {
		page = append(page, byKey[key])
	}

	if end == len(keys) {
		return page, "", nil
	}

	return page, base64.URLEncoding.EncodeToString([]byte(certificateTokenPrefix + keys[end])), nil
}
