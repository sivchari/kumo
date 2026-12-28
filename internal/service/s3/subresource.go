package s3

import (
	"maps"
	"net/http"
	"slices"
	"strings"
)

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

// signatureParams are the query parameters that sign a request and select
// nothing: those of Signature Version 2 presigned URLs, where botocore and the
// JavaScript SDK also put the content headers, and those of CloudFront signed
// URLs, which kumo's edge forwards to the origin.
var signatureParams = []string{
	"AWSAccessKeyId", "Signature", headerExpires,
	"content-type", "content-md5", "Content-Type", "Content-MD5",
	"Policy", "Key-Pair-Id", "Hash-Algorithm",
}

// isRequestParam reports whether the query parameter describes the request
// itself. S3 ignores every parameter that begins with "x-", which covers x-id
// and the X-Amz-* ones of Signature Version 4.
func isRequestParam(name string) bool {
	return strings.HasPrefix(strings.ToLower(name), "x-") || slices.Contains(signatureParams, name)
}

// rejectUnserved answers a request that must not reach the handler of its path,
// and reports whether it did. served lists the sub-resources the caller
// dispatches, and plain the parameters its operation on the path itself reads.
//
// A read ignores parameters that are no sub-resource, as S3 does, so that
// cache-busting URLs keep working. A write refuses them: a sub-resource kumo
// does not know of would otherwise overwrite or delete the bucket or object.
func rejectUnserved(w http.ResponseWriter, r *http.Request, served []string, plain ...string) bool {
	query := r.URL.Query()
	names := slices.Sorted(maps.Keys(query))
	selected := false

	for _, name := range names {
		methods, ok := subresourceMethods[name]
		if !ok {
			continue
		}

		if !slices.Contains(served, name) {
			writeUnservedError(w, r, name, methods)

			return true
		}

		selected = true
	}

	if selected || r.Method == http.MethodGet || r.Method == http.MethodHead {
		return false
	}

	for _, name := range names {
		if !slices.Contains(plain, name) && !isRequestParam(name) {
			writeS3Error(w, r, errCodeNotImplemented, "The "+name+" query parameter is not implemented", http.StatusNotImplemented)

			return true
		}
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
