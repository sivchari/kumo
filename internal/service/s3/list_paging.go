package s3

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"
)

const (
	// The largest page of each listing, which is also its default. ListBuckets
	// has no default: without any of its parameters it lists every bucket.
	maxKeysPerPage    = 1000
	maxUploadsPerPage = 1000
	maxPartsPerPage   = 1000
	maxBucketsPerPage = 10000

	// fetchAllEntries asks storage for everything, to be paged by the handler.
	fetchAllEntries = 1 << 30
)

const (
	errCodeInvalidArgument = "InvalidArgument"

	msgVersionMarkerWithoutKey = "A version-id marker cannot be specified without a key marker."
	msgInvalidContinuation     = "The continuation token provided is incorrect"
)

// countParam reads a query parameter that sizes or places a page, which is
// fallback when the request does not set it. For a value that is not a
// non-negative integer it writes InvalidArgument and reports false.
func countParam(w http.ResponseWriter, r *http.Request, name string, fallback int) (int, bool) {
	raw := r.URL.Query().Get(name)
	if raw == "" {
		return fallback, true
	}

	value, err := strconv.ParseInt(raw, 10, 32)
	if err != nil || value < 0 {
		writeS3Error(w, r, errCodeInvalidArgument,
			fmt.Sprintf("Provided %s not an integer or within integer range", name), http.StatusBadRequest)

		return 0, false
	}

	return int(value), true
}

// firstPage returns up to size of the entries, and whether that leaves some
// out. A size of zero asks for nothing, so its empty page is not truncated: it
// gives the caller no place to continue from.
func firstPage[T any](entries []T, size int) ([]T, bool) {
	if size == 0 {
		return nil, false
	}

	if len(entries) <= size {
		return entries, false
	}

	return entries[:size], true
}

// versionsAfter returns the versions that follow the markers, of versions
// sorted by key with the newest of a key first. The marked version may be gone,
// as when a bucket is emptied page by page. It also reports whether the newest
// version of the first key returned is left out.
func versionsAfter(versions []Object, keyMarker, versionIDMarker string) ([]Object, bool) {
	if keyMarker == "" {
		return versions, false
	}

	start := sort.Search(len(versions), func(i int) bool { return versions[i].Key >= keyMarker })
	end := sort.Search(len(versions), func(i int) bool { return versions[i].Key > keyMarker })

	if versionIDMarker == "" {
		return versions[end:], false
	}

	ofKey := versions[start:end]
	skip := slices.IndexFunc(ofKey, func(v Object) bool { return v.VersionID == versionIDMarker }) + 1

	if skip == 0 {
		for skip < len(ofKey) && newerVersionID(ofKey[skip].VersionID, versionIDMarker) {
			skip++
		}
	}

	return versions[start+skip:], skip > 0 && skip < len(ofKey)
}

// newerVersionID reports whether the version id was issued after other. The
// null version has no place among the numbered ones.
func newerVersionID(id, other string) bool {
	number, ok := strings.CutPrefix(id, "v")
	otherNumber, otherOk := strings.CutPrefix(other, "v")

	n, err := strconv.Atoi(number)
	m, otherErr := strconv.Atoi(otherNumber)

	return ok && otherOk && err == nil && otherErr == nil && n > m
}

// uploadsAfter returns the uploads that follow the markers, of uploads sorted
// by key and then upload id. Without a key marker the upload id marker is
// ignored.
func uploadsAfter(uploads []*MultipartUpload, keyMarker, uploadIDMarker string) []*MultipartUpload {
	if keyMarker == "" {
		return uploads
	}

	start := sort.Search(len(uploads), func(i int) bool {
		if uploads[i].Key != keyMarker {
			return uploads[i].Key > keyMarker
		}

		return uploadIDMarker != "" && uploads[i].UploadID > uploadIDMarker
	})

	return uploads[start:]
}

// readPartsPageParams reads the page size and the part number marker of
// ListParts. For a value it cannot use it writes InvalidArgument and reports
// false.
func readPartsPageParams(w http.ResponseWriter, r *http.Request) (size, marker int, ok bool) {
	size, ok = countParam(w, r, "max-parts", maxPartsPerPage)
	if !ok {
		return 0, 0, false
	}

	marker, ok = countParam(w, r, "part-number-marker", 0)

	return min(size, maxPartsPerPage), marker, ok
}

// toPartInfos returns the parts as ListParts reports them.
func toPartInfos(parts []*Part) []PartInfo {
	infos := make([]PartInfo, len(parts))
	for i, p := range parts {
		infos[i] = PartInfo{
			PartNumber:   p.PartNumber,
			LastModified: p.LastModified.UTC().Format(timeFormatISO),
			ETag:         p.ETag,
			Size:         p.Size,
		}
	}

	return infos
}

// bucketPageRequest is what ListBuckets was asked to list.
type bucketPageRequest struct {
	prefix string
	after  string
	size   int
}

// readBucketPageRequest reads the parameters of ListBuckets. For a value it
// cannot use it writes InvalidArgument and reports false.
func readBucketPageRequest(w http.ResponseWriter, r *http.Request) (bucketPageRequest, bool) {
	query := r.URL.Query()
	req := bucketPageRequest{prefix: query.Get("prefix"), size: fetchAllEntries}

	if query.Has("prefix") || query.Has("continuation-token") {
		req.size = maxBucketsPerPage
	}

	after, err := base64.URLEncoding.DecodeString(query.Get("continuation-token"))
	if err != nil {
		writeS3Error(w, r, errCodeInvalidArgument, msgInvalidContinuation, http.StatusBadRequest)

		return req, false
	}

	req.after = string(after)

	if !query.Has("max-buckets") {
		return req, true
	}

	size, err := strconv.Atoi(query.Get("max-buckets"))
	if err != nil || size < 1 || size > maxBucketsPerPage {
		writeS3Error(w, r, errCodeInvalidArgument,
			fmt.Sprintf("max-buckets must be between 1 and %d", maxBucketsPerPage), http.StatusBadRequest)

		return req, false
	}

	req.size = size

	return req, true
}

// page returns the buckets to list, of buckets sorted by name, and the token of
// the page after them if there is one.
func (req bucketPageRequest) page(buckets []Bucket) ([]Bucket, string) {
	matching := slices.DeleteFunc(buckets, func(b Bucket) bool {
		return !strings.HasPrefix(b.Name, req.prefix) || (req.after != "" && b.Name <= req.after)
	})

	page, truncated := firstPage(matching, req.size)
	if !truncated {
		return page, ""
	}

	return page, base64.URLEncoding.EncodeToString([]byte(page[len(page)-1].Name))
}
