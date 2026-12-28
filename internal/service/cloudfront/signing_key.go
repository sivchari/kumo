package cloudfront

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"net/http"
	"strconv"
)

// signingListMaxItems is the page size of ListPublicKeys and ListKeyGroups
// without MaxItems.
const signingListMaxItems = 100

// parsePublicKey parses a PEM-encoded public key.
func parsePublicKey(encoded string) (crypto.PublicKey, error) {
	block, _ := pem.Decode([]byte(encoded))
	if block == nil {
		return nil, fmt.Errorf("no PEM block found")
	}

	key, err := x509.ParsePKIXPublicKey(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("parse public key: %w", err)
	}

	return key, nil
}

// validatePublicKey accepts the keys CloudFront does, RSA 2048 and ECDSA P-256
// in PEM. See PublicKeyConfig in the API reference.
func validatePublicKey(encoded string) error {
	invalid := &Error{Code: errInvalidArgument, Message: "EncodedKey must be an RSA 2048 or ECDSA P-256 public key in PEM format."}

	parsed, err := parsePublicKey(encoded)
	if err != nil {
		return invalid
	}

	switch key := parsed.(type) {
	case *rsa.PublicKey:
		if key.N.BitLen() == 2048 {
			return nil
		}
	case *ecdsa.PublicKey:
		if key.Curve == elliptic.P256() {
			return nil
		}
	}

	return invalid
}

// signingPage reads Marker and MaxItems; on failure the error response has
// been written.
func signingPage(w http.ResponseWriter, r *http.Request) (marker string, maxItems int, ok bool) {
	query := r.URL.Query()
	maxItems = signingListMaxItems

	if raw := query.Get("MaxItems"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 {
			writeCloudFrontError(w, errInvalidArgument, "MaxItems must be a positive integer.", http.StatusBadRequest)

			return "", 0, false
		}

		maxItems = n
	}

	return query.Get("Marker"), maxItems, true
}

// requireCurrentETag rejects a delete whose If-Match header is missing or is
// not etag; on failure the error response has been written.
func requireCurrentETag(w http.ResponseWriter, r *http.Request, etag string) bool {
	ifMatch := r.Header.Get("If-Match")

	err := requireIfMatch(ifMatch)
	if err == nil {
		err = checkIfMatch(etag, ifMatch)
	}

	if err != nil {
		handleSigningStorageError(w, err)

		return false
	}

	return true
}
