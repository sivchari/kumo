package s3

import (
	"net/http"
	"slices"
	"strings"
)

const (
	storageClassHeader = "X-Amz-Storage-Class"
	// awsChunkedEncoding is the coding of the framing SDKs upload a body in.
	awsChunkedEncoding = "aws-chunked"

	errCodeInvalidStorageClass     = "InvalidStorageClass"
	errCodeInvalidRedirectLocation = "InvalidRedirectLocation"
)

// storageClasses are the values x-amz-storage-class accepts.
var storageClasses = []string{
	storageClassStandard, "REDUCED_REDUNDANCY", "STANDARD_IA", "ONEZONE_IA", "INTELLIGENT_TIERING",
	"GLACIER", "DEEP_ARCHIVE", "OUTPOSTS", "GLACIER_IR", "SNOW", "EXPRESS_ONEZONE",
	"FSX_OPENZFS", "FSX_ONTAP", "AWS_BACKUP_WARM", "AWS_BACKUP_LOW_COST_WARM",
}

// SystemMetadata holds the system-defined metadata a client sets on an object,
// apart from Content-Type.
//
// An empty field is a header S3 does not return, so StorageClass is empty for
// STANDARD.
type SystemMetadata struct {
	CacheControl            string
	ContentDisposition      string
	ContentEncoding         string
	ContentLanguage         string
	Expires                 string
	WebsiteRedirectLocation string
	StorageClass            string
}

// systemMetadataFromHeader reads the system-defined metadata of a request,
// failing for a storage class or a redirect location that S3 refuses.
func systemMetadataFromHeader(header http.Header) (SystemMetadata, error) {
	var m SystemMetadata

	for name, field := range m.fields() {
		*field = header.Get(name)
	}

	// S3 removes the aws-chunked framing of a body, so it does not record the coding.
	codings := slices.DeleteFunc(strings.Split(strings.Join(header.Values("Content-Encoding"), ","), ","), func(coding string) bool {
		return strings.EqualFold(strings.TrimSpace(coding), awsChunkedEncoding)
	})
	m.ContentEncoding = strings.TrimSpace(strings.Join(codings, ","))

	if m.StorageClass != "" && !slices.Contains(storageClasses, m.StorageClass) {
		return SystemMetadata{}, &ObjectError{Code: errCodeInvalidStorageClass, Message: "The storage class you specified is not valid"}
	}

	if m.StorageClass == storageClassStandard {
		m.StorageClass = ""
	}

	redirect := m.WebsiteRedirectLocation
	if redirect != "" && !strings.HasPrefix(redirect, "/") && !strings.HasPrefix(redirect, "http://") && !strings.HasPrefix(redirect, "https://") {
		return SystemMetadata{}, &ObjectError{Code: errCodeInvalidRedirectLocation, Message: "The website redirect location must have a prefix of 'http://' or 'https://' or '/'."}
	}

	return m, nil
}

// fields maps the header name of each value to the field holding it.
//
// Every name has a capital letter, so none collides with a user-defined
// metadata name in a Storage metadata map, which is lowercase.
func (m *SystemMetadata) fields() map[string]*string {
	return map[string]*string{
		"Cache-Control":                   &m.CacheControl,
		"Content-Disposition":             &m.ContentDisposition,
		"Content-Encoding":                &m.ContentEncoding,
		"Content-Language":                &m.ContentLanguage,
		"Expires":                         &m.Expires,
		"X-Amz-Website-Redirect-Location": &m.WebsiteRedirectLocation,
		storageClassHeader:                &m.StorageClass,
	}
}

// addTo records the values of m in a Storage metadata map.
func (m *SystemMetadata) addTo(metadata map[string]string) {
	for name, field := range m.fields() {
		if *field != "" {
			metadata[name] = *field
		}
	}
}

// take moves the values addTo recorded out of metadata into m.
func (m *SystemMetadata) take(metadata map[string]string) {
	for name, field := range m.fields() {
		*field = metadata[name]
		delete(metadata, name)
	}
}

// writeHeaders sets the response headers of m, keeping any that a response-*
// query parameter has already set.
func (m *SystemMetadata) writeHeaders(w http.ResponseWriter) {
	for name, field := range m.fields() {
		if *field != "" {
			setIfAbsent(w, name, *field)
		}
	}
}
