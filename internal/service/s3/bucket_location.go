package s3

import (
	"encoding/xml"
	"net/http"
	"net/netip"
	"regexp"
	"slices"
	"strings"
)

// defaultRegion is the region S3 names with an empty location constraint.
const defaultRegion = "us-east-1"

// bucketName matches the characters and the length of a bucket name, which
// begins and ends with a letter or a number.
var bucketName = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]{1,61}[a-z0-9]$`)

// reservedBucketPrefixes and reservedBucketSuffixes are what S3 keeps for
// itself in a general purpose bucket name. A name may not end in "-an" either,
// outside an account regional namespace, which kumo does not model.
var (
	reservedBucketPrefixes = []string{"xn--", "sthree-", "amzn-s3-demo-"}
	reservedBucketSuffixes = []string{"-s3alias", "--ol-s3", ".mrap", "--x-s3", "--table-s3"}
)

// validBucketName reports whether name follows the naming rules of a general
// purpose bucket.
func validBucketName(name string) bool {
	if _, err := netip.ParseAddr(name); err == nil {
		return false
	}

	return bucketName.MatchString(name) && !strings.Contains(name, "..") &&
		!slices.ContainsFunc(reservedBucketPrefixes, func(prefix string) bool { return strings.HasPrefix(name, prefix) }) &&
		!slices.ContainsFunc(reservedBucketSuffixes, func(suffix string) bool { return strings.HasSuffix(name, suffix) })
}

// location returns the location constraint of the bucket c asks for, empty for
// the default region.
func (c *CreateBucketConfiguration) location() string {
	if c == nil || c.LocationConstraint == defaultRegion {
		return ""
	}

	return c.LocationConstraint
}

// GetBucketLocation handles GET /{bucket}?location.
func (s *Service) GetBucketLocation(w http.ResponseWriter, r *http.Request) {
	location, err := s.storage.GetBucketLocation(r.Context(), r.PathValue("bucket"))
	if err != nil {
		writeBucketErrorOrInternal(w, r, err)

		return
	}

	writeXMLResponse(w, struct {
		XMLName xml.Name `xml:"LocationConstraint"`
		Xmlns   string   `xml:"xmlns,attr,omitempty"`
		Value   string   `xml:",chardata"`
	}{Xmlns: s3Namespace, Value: location})
}
