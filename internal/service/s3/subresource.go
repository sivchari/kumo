package s3

import (
	"maps"
	"net/http"
	"net/url"
	"slices"
)

// listType selects ListObjectsV2.
const listType = "list-type"

// The methods the S3 API has an operation for, by sub-resource.
var (
	methodsRead       = []string{http.MethodGet}
	methodsReadWrite  = []string{http.MethodGet, http.MethodPut}
	methodsManaged    = []string{http.MethodGet, http.MethodPut, http.MethodDelete}
	methodsMetadata   = []string{http.MethodGet, http.MethodPost, http.MethodDelete}
	methodsMultipart  = []string{http.MethodGet, http.MethodPost}
	methodsUpdate     = []string{http.MethodPut}
	methodsSubmission = []string{http.MethodPost}
)

// subresourceMethods maps every query parameter that selects a sub-resource in
// the S3 API to the methods the API has an operation for. A request carrying one
// of them addresses that sub-resource, never the bucket or object in its path.
var subresourceMethods = map[string][]string{
	"abac":                       methodsReadWrite,
	"accelerate":                 methodsReadWrite,
	subresourceACL:               methodsReadWrite,
	"analytics":                  methodsManaged,
	"annotation":                 methodsManaged,
	"attributes":                 methodsRead,
	subresourceCORS:              methodsManaged,
	"default-storage-class":      methodsReadWrite,
	subresourceDelete:            methodsSubmission,
	subresourceEncryption:        methodsManaged,
	"intelligent-tiering":        methodsManaged,
	"inventory":                  methodsManaged,
	subresourceLegalHold:         methodsReadWrite,
	subresourceLifecycle:         methodsManaged,
	listType:                     methodsRead,
	"location":                   methodsRead,
	subresourceLogging:           methodsReadWrite,
	"metadataAnnotationTable":    methodsUpdate,
	"metadataConfiguration":      methodsMetadata,
	"metadataInventoryTable":     methodsUpdate,
	"metadataJournalTable":       methodsUpdate,
	"metadataTable":              methodsMetadata,
	"metrics":                    methodsManaged,
	subresourceNotification:      methodsReadWrite,
	subresourceObjectLock:        methodsReadWrite,
	"ownershipControls":          methodsManaged,
	"part":                       methodsRead,
	subresourcePolicy:            methodsManaged,
	"policyStatus":               methodsRead,
	subresourcePublicAccessBlock: methodsManaged,
	"renameObject":               methodsUpdate,
	"replication":                methodsManaged,
	"requestPayment":             methodsReadWrite,
	"restore":                    methodsSubmission,
	subresourceRetention:         methodsReadWrite,
	"select":                     methodsSubmission,
	"session":                    methodsRead,
	subresourceTagging:           methodsManaged,
	"torrent":                    methodsRead,
	subresourceUploads:           methodsMultipart,
	subresourceVersioning:        methodsReadWrite,
	subresourceVersions:          methodsRead,
	subresourceWebsite:           methodsManaged,
}

// rejectUnserved answers a request that must not reach the handler of its path,
// and reports whether it did. served lists the sub-resources the caller
// dispatches. Any parameter that is no sub-resource is ignored, as S3 does.
//
// A write whose query does not parse is refused: url.Values would drop the pair,
// and with it the sub-resource it may name. A read destroys nothing and ignores
// the pair.
func rejectUnserved(w http.ResponseWriter, r *http.Request, served []string) bool {
	isRead := r.Method == http.MethodGet || r.Method == http.MethodHead

	query, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil && !isRead {
		writeS3Error(w, r, "InvalidURI", "The specified URI couldn't be parsed.", http.StatusBadRequest)

		return true
	}

	// An empty versionId names no version, and must not pass for none given.
	if r.PathValue("key") != "" && query.Has("versionId") && query.Get("versionId") == "" {
		writeS3Error(w, r, errCodeInvalidArgument, "Version id cannot be the empty string", http.StatusBadRequest)

		return true
	}

	// list-type only names a form of listing, so a read without one ignores it.
	for _, name := range slices.Sorted(maps.Keys(query)) {
		methods, ok := subresourceMethods[name]
		if !ok || slices.Contains(served, name) || (isRead && name == listType) {
			continue
		}

		writeUnservedError(w, r, name, methods)

		return true
	}

	return false
}

// writeUnservedError answers MethodNotAllowed where S3 has no operation for the
// method on the sub-resource, and NotImplemented where only kumo lacks it.
func writeUnservedError(w http.ResponseWriter, r *http.Request, name string, methods []string) {
	method := r.Method
	if method == http.MethodHead {
		method = http.MethodGet
	}

	if !slices.Contains(methods, method) {
		writeS3Error(w, r, errCodeMethodNotAllowed, msgMethodNotAllowed, http.StatusMethodNotAllowed)

		return
	}

	writeS3Error(w, r, errCodeNotImplemented, "The "+name+" sub-resource is not implemented", http.StatusNotImplemented)
}

// servedSubresources lists the sub-resources of a dispatch table, and also.
func servedSubresources(table []subresourceHandler, also ...string) []string {
	served := slices.Clone(also)

	for _, sub := range table {
		served = append(served, sub.key)
	}

	return served
}
