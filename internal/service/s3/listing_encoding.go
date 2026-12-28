package s3

import (
	"net/http"
	"net/url"
	"strings"
)

// encodingTypeURL is the only encoding-type of a listing.
const encodingTypeURL = "url"

// requestedEncoding returns the encoding-type of a listing request, empty for
// none. For another than url it writes InvalidArgument and reports false.
func requestedEncoding(w http.ResponseWriter, r *http.Request) (string, bool) {
	encoding := r.URL.Query().Get("encoding-type")
	if encoding != "" && encoding != encodingTypeURL {
		writeS3Error(w, r, errCodeInvalidArgument, "Invalid Encoding Method specified in Request", http.StatusBadRequest)

		return "", false
	}

	return encoding, true
}

// encodeNames writes each name as encoding-type=url asks: form encoded, so that
// a space is "+", with "/" left as it is.
func encodeNames(names ...*string) {
	for _, name := range names {
		*name = strings.ReplaceAll(url.QueryEscape(*name), "%2F", "/")
	}
}

func encodePrefixes(prefixes []CommonPrefix) {
	for i := range prefixes {
		encodeNames(&prefixes[i].Prefix)
	}
}

// encodeKeys encodes the elements of the listing that hold key names, if
// encoding asks for it.
func (l *ListBucketResult) encodeKeys(encoding string) {
	if encoding == "" {
		return
	}

	l.EncodingType = encoding
	encodeNames(&l.Prefix, &l.Delimiter, &l.StartAfter)
	encodePrefixes(l.CommonPrefixes)

	for i := range l.Contents {
		encodeNames(&l.Contents[i].Key)
	}
}

func (l *ListBucketResultV1) encodeKeys(encoding string) {
	if encoding == "" {
		return
	}

	l.EncodingType = encoding
	encodeNames(&l.Prefix, &l.Delimiter, &l.Marker, &l.NextMarker)
	encodePrefixes(l.CommonPrefixes)

	for i := range l.Contents {
		encodeNames(&l.Contents[i].Key)
	}
}

func (l *ListVersionsResult) encodeKeys(encoding string) {
	if encoding == "" {
		return
	}

	l.EncodingType = encoding
	encodeNames(&l.Prefix, &l.Delimiter, &l.KeyMarker, &l.NextKeyMarker)
	encodePrefixes(l.CommonPrefixes)

	for i := range l.Versions {
		encodeNames(&l.Versions[i].Key)
	}

	for i := range l.DeleteMarkers {
		encodeNames(&l.DeleteMarkers[i].Key)
	}
}

func (l *ListMultipartUploadsResult) encodeKeys(encoding string) {
	if encoding == "" {
		return
	}

	l.EncodingType = encoding
	encodeNames(&l.Prefix, &l.Delimiter, &l.KeyMarker, &l.NextKeyMarker)
	encodePrefixes(l.CommonPrefixes)

	for i := range l.Uploads {
		encodeNames(&l.Uploads[i].Key)
	}
}
