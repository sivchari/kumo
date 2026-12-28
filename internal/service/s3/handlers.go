package s3

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
)

const (
	xmlHeader      = `<?xml version="1.0" encoding="UTF-8"?>`
	s3Namespace    = "http://s3.amazonaws.com/doc/2006-03-01/"
	timeFormatISO  = "2006-01-02T15:04:05.000Z"
	timeFormatHTTP = "Mon, 02 Jan 2006 15:04:05 GMT"

	// contentTypeHeader is the canonical "Content-Type" string. Hoisted
	// to a const because the metadata-pass loop excludes it in three
	// different handlers — goconst was flagging the literal.
	contentTypeHeader = "Content-Type"

	taggingDirectiveHeader  = "X-Amz-Tagging-Directive"
	taggingDirectiveCopy    = "COPY"
	taggingDirectiveReplace = "REPLACE"
	taggingHeader           = "X-Amz-Tagging"

	metadataDirectiveHeader  = "X-Amz-Metadata-Directive"
	metadataDirectiveCopy    = "COPY"
	metadataDirectiveReplace = "REPLACE"

	// S3 error codes, shared across handlers.go/storage.go/conditional.go and
	// the bucket_*.go/object_*.go handlers.
	errCodeNoSuchBucket          = "NoSuchBucket"
	errCodeBucketAlreadyOwned    = "BucketAlreadyOwnedByYou"
	errCodeNoSuchKey             = "NoSuchKey"
	errCodeNoSuchUpload          = "NoSuchUpload"
	errCodeInvalidPart           = "InvalidPart"
	errCodeMalformedXML          = "MalformedXML"
	errCodeInvalidTag            = "InvalidTag"
	errCodePreconditionFailed    = "PreconditionFailed"
	errCodeNotImplemented        = "NotImplemented"
	errCodeMethodNotAllowed      = "MethodNotAllowed"
	errCodeAuthQueryParamsError  = "AuthorizationQueryParametersError"
	errCodeInvalidPolicyDocument = "InvalidPolicyDocument"
	msgBucketNotExist            = "The specified bucket does not exist"
	msgKeyNotExist               = "The specified key does not exist."
	msgMethodNotAllowed          = "The specified method is not allowed against this resource."
	xsiNamespaceAttr             = "http://www.w3.org/2001/XMLSchema-instance"
	ownerDisplayName             = "owner"
	headerExpires                = "Expires"
	ownerID                      = "owner-id"
	storageClassStandard         = "STANDARD"
	msgUploadNotExist            = "The specified upload does not exist"

	eventObjectCreatedAll  = "s3:ObjectCreated:*"
	eventObjectCreatedPut  = "s3:ObjectCreated:Put"
	eventObjectCreatedCopy = "s3:ObjectCreated:Copy"
	eventObjectCreatedCMU  = "s3:ObjectCreated:CompleteMultipartUpload"
	eventObjectCreatedPost = "s3:ObjectCreated:Post"

	eventObjectRemovedDelete = "s3:ObjectRemoved:Delete"
	eventObjectRemovedMarker = "s3:ObjectRemoved:DeleteMarkerCreated"
)

// Route Dispatchers - dispatch based on query parameters

// Bucket sub-resource query-parameter keys, shared by the dispatch tables
// below.
const (
	subresourceVersioning        = "versioning"
	subresourcePublicAccessBlock = "publicAccessBlock"
	subresourceEncryption        = "encryption"
	subresourcePolicy            = "policy"
	subresourceLogging           = "logging"
	subresourceVersions          = "versions"
	subresourceUploads           = "uploads"
	subresourceWebsite           = "website"
	subresourceLifecycle         = "lifecycle"
	subresourceCORS              = "cors"
	subresourceNotification      = "notification"
	subresourceTagging           = "tagging"
	subresourceObjectLock        = "object-lock"
	subresourceACL               = "acl"
	subresourceLocation          = "location"
	subresourceRetention         = "retention"
	subresourceLegalHold         = "legal-hold"
	subresourceDelete            = "delete"
)

// subresourceHandler pairs a bucket query-parameter key with the handler that
// serves it. AWS treats sub-resource selectors as mutually exclusive, so the
// first present key wins.
type subresourceHandler struct {
	key     string
	handler func(*Service, http.ResponseWriter, *http.Request)
}

// bucketGetSubresources maps a GET query-parameter key to its handler, in the
// order they must be checked.
var bucketGetSubresources = []subresourceHandler{
	{subresourceVersioning, (*Service).GetBucketVersioning},
	{subresourcePublicAccessBlock, (*Service).GetPublicAccessBlock},
	{subresourceEncryption, (*Service).GetBucketEncryption},
	{subresourcePolicy, (*Service).GetBucketPolicy},
	{subresourceLogging, (*Service).GetBucketLogging},
	{subresourceVersions, (*Service).ListObjectVersions},
	{subresourceUploads, (*Service).ListMultipartUploads},
	{subresourceWebsite, (*Service).GetBucketWebsite},
	{subresourceLifecycle, (*Service).GetBucketLifecycleConfiguration},
	{subresourceCORS, (*Service).GetBucketCors},
	{subresourceNotification, (*Service).GetBucketNotificationConfiguration},
	{subresourceTagging, (*Service).GetBucketTagging},
	{subresourceObjectLock, (*Service).GetObjectLockConfiguration},
	{subresourceACL, (*Service).GetBucketACL},
	{subresourceLocation, (*Service).GetBucketLocation},
}

// bucketPutSubresources maps a PUT query-parameter key to its handler, in the
// order they must be checked. A PUT carrying none of them creates the bucket.
var bucketPutSubresources = []subresourceHandler{
	{subresourceVersioning, (*Service).PutBucketVersioning},
	{subresourceNotification, (*Service).PutBucketNotificationConfiguration},
	{subresourceCORS, (*Service).PutBucketCors},
	{subresourcePublicAccessBlock, (*Service).PutPublicAccessBlock},
	{subresourceEncryption, (*Service).PutBucketEncryption},
	{subresourcePolicy, (*Service).PutBucketPolicy},
	{subresourceLogging, (*Service).PutBucketLogging},
	{subresourceWebsite, (*Service).PutBucketWebsite},
	{subresourceLifecycle, (*Service).PutBucketLifecycleConfiguration},
	{subresourceTagging, (*Service).PutBucketTagging},
	{subresourceObjectLock, (*Service).PutObjectLockConfiguration},
	{subresourceACL, (*Service).PutBucketACL},
}

// bucketDeleteSubresources maps a DELETE query-parameter key to its handler, in
// the order they must be checked. A DELETE carrying none of them removes the
// bucket.
var bucketDeleteSubresources = []subresourceHandler{
	{subresourcePublicAccessBlock, (*Service).DeletePublicAccessBlock},
	{subresourceEncryption, (*Service).DeleteBucketEncryption},
	{subresourcePolicy, (*Service).DeleteBucketPolicy},
	{subresourceWebsite, (*Service).DeleteBucketWebsite},
	{subresourceLifecycle, (*Service).DeleteBucketLifecycle},
	{subresourceTagging, (*Service).DeleteBucketTagging},
	{subresourceCORS, (*Service).DeleteBucketCors},
}

// dispatchBucketSubresource invokes the first registered sub-resource handler
// whose query key is present and reports whether one ran.
func dispatchBucketSubresource(s *Service, w http.ResponseWriter, r *http.Request, subresources []subresourceHandler) bool {
	query := r.URL.Query()

	for _, sub := range subresources {
		if _, ok := query[sub.key]; ok {
			sub.handler(s, w, r)

			return true
		}
	}

	return false
}

// handleBucketGet dispatches GET /{bucket} requests based on query parameters.
func (s *Service) handleBucketGet(w http.ResponseWriter, r *http.Request) {
	// The second list is what serveBucketSubresourceStub answers.
	served := servedSubresources(bucketGetSubresources,
		"accelerate", "requestPayment", "replication", "ownershipControls")
	if rejectUnserved(w, r, served) {
		return
	}

	if dispatchBucketSubresource(s, w, r, bucketGetSubresources) {
		return
	}

	if handled := s.serveBucketSubresourceStub(w, r); handled {
		return
	}

	if r.URL.Query().Get("list-type") == "2" {
		s.ListObjects(w, r)

		return
	}

	s.ListObjectsV1(w, r)
}

// serveBucketSubresourceStub handles GET requests for bucket sub-resources that
// kumo does not model. Some sub-resources (accelerate, requestPayment) always
// return a default response in real S3; others return a specific NoSuch* error
// code. Returns true when the request was handled.
func (s *Service) serveBucketSubresourceStub(w http.ResponseWriter, r *http.Request) bool {
	q := r.URL.Query()

	switch {
	case q.Has("accelerate"):
		writeXMLResponse(w, struct {
			XMLName xml.Name `xml:"AccelerateConfiguration"`
			Xmlns   string   `xml:"xmlns,attr,omitempty"`
			Status  string   `xml:"Status,omitempty"`
		}{Xmlns: s3Namespace})
	case q.Has("requestPayment"):
		writeXMLResponse(w, struct {
			XMLName xml.Name `xml:"RequestPaymentConfiguration"`
			Xmlns   string   `xml:"xmlns,attr,omitempty"`
			Payer   string   `xml:"Payer"`
		}{Xmlns: s3Namespace, Payer: "BucketOwner"})
	default:
		errCode, ok := bucketSubresourceErrorCode(q)
		if !ok {
			return false
		}

		writeS3Error(w, r, errCode, "The "+errCode+" sub-resource is not configured", http.StatusNotFound)
	}

	return true
}

// bucketSubresourceErrorCode maps a GET ?<sub-resource> query to the AWS error
// code returned when the sub-resource is unconfigured.
func bucketSubresourceErrorCode(q map[string][]string) (string, bool) {
	mapping := map[string]string{
		"cors":              "NoSuchCORSConfiguration",
		"replication":       "ReplicationConfigurationNotFoundError",
		"ownershipControls": "OwnershipControlsNotFoundError",
	}

	for key, code := range mapping {
		if _, ok := q[key]; ok {
			return code, true
		}
	}

	return "", false
}

// handleBucketPost dispatches POST /{bucket} requests based on query parameters.
func (s *Service) handleBucketPost(w http.ResponseWriter, r *http.Request) {
	if rejectUnserved(w, r, []string{subresourceDelete}) {
		return
	}

	if _, ok := r.URL.Query()[subresourceDelete]; ok {
		s.DeleteObjects(w, r)

		return
	}

	// Browser-based "presigned POST" uploads arrive as multipart/form-data.
	if strings.HasPrefix(r.Header.Get(contentTypeHeader), "multipart/form-data") {
		s.PostObject(w, r)

		return
	}

	writeS3Error(w, r, "InvalidRequest", "Invalid request", http.StatusBadRequest)
}

// handleBucketHead dispatches HEAD /{bucket} requests based on query parameters.
func (s *Service) handleBucketHead(w http.ResponseWriter, r *http.Request) {
	if rejectUnserved(w, r, nil) {
		return
	}

	s.HeadBucket(w, r)
}

// handleObjectHead dispatches HEAD /{bucket}/{key} requests based on query parameters.
func (s *Service) handleObjectHead(w http.ResponseWriter, r *http.Request) {
	if rejectUnserved(w, r, nil) {
		return
	}

	s.HeadObject(w, r)
}

// handleObjectPut dispatches PUT /{bucket}/{key} requests based on query parameters.
func (s *Service) handleObjectPut(w http.ResponseWriter, r *http.Request) {
	if rejectUnserved(w, r, []string{subresourceACL, subresourceTagging}) {
		return
	}

	if r.URL.Query().Has("acl") {
		s.PutObjectACL(w, r)

		return
	}

	if r.URL.Query().Has("tagging") {
		s.PutObjectTagging(w, r)

		return
	}

	// Either parameter names a part; UploadPart refuses one without the other.
	if r.URL.Query().Has("uploadId") || r.URL.Query().Has("partNumber") {
		if r.Header.Get("X-Amz-Copy-Source") != "" {
			s.UploadPartCopy(w, r)

			return
		}

		s.UploadPart(w, r)

		return
	}

	if r.Header.Get("X-Amz-Copy-Source") != "" {
		s.CopyObject(w, r)

		return
	}

	s.PutObject(w, r)
}

// handleObjectGet dispatches GET /{bucket}/{key} requests based on query parameters.
func (s *Service) handleObjectGet(w http.ResponseWriter, r *http.Request) {
	if rejectUnserved(w, r, []string{subresourceACL, subresourceTagging}) {
		return
	}

	if r.URL.Query().Has("acl") {
		s.GetObjectACL(w, r)

		return
	}

	if r.URL.Query().Has("tagging") {
		s.GetObjectTagging(w, r)

		return
	}

	if r.URL.Query().Get("uploadId") != "" {
		s.ListParts(w, r)

		return
	}

	s.GetObject(w, r)
}

// handleObjectDelete dispatches DELETE /{bucket}/{key} requests based on query parameters.
func (s *Service) handleObjectDelete(w http.ResponseWriter, r *http.Request) {
	if rejectUnserved(w, r, []string{subresourceTagging}) {
		return
	}

	if r.URL.Query().Has(subresourceTagging) {
		s.DeleteObjectTagging(w, r)

		return
	}

	// An empty uploadId is still an abort, not a delete of the object.
	if r.URL.Query().Has("uploadId") {
		s.AbortMultipartUpload(w, r)

		return
	}

	s.DeleteObject(w, r)
}

// handleObjectPost dispatches POST /{bucket}/{key} requests based on query parameters.
func (s *Service) handleObjectPost(w http.ResponseWriter, r *http.Request) {
	if rejectUnserved(w, r, []string{subresourceUploads, "restore"}) {
		return
	}

	if _, ok := r.URL.Query()["uploads"]; ok {
		s.CreateMultipartUpload(w, r)

		return
	}

	if r.URL.Query().Get("uploadId") != "" {
		s.CompleteMultipartUpload(w, r)

		return
	}

	if _, ok := r.URL.Query()["restore"]; ok {
		s.RestoreObject(w, r)

		return
	}

	writeS3Error(w, r, "InvalidRequest", "Invalid request", http.StatusBadRequest)
}

// ListBuckets handles GET / - list all buckets.
func (s *Service) ListBuckets(w http.ResponseWriter, r *http.Request) {
	req, ok := readBucketPageRequest(w, r)
	if !ok {
		return
	}

	all, err := s.storage.ListBuckets(r.Context())
	if err != nil {
		writeS3Error(w, r, "InternalError", "Internal server error", http.StatusInternalServerError)

		return
	}

	buckets, continuationToken := req.page(all)
	bucketInfos := make([]BucketInfo, len(buckets))

	for i, b := range buckets {
		bucketInfos[i] = BucketInfo{
			Name:         b.Name,
			CreationDate: b.CreationDate.UTC().Format(timeFormatISO),
			BucketArn:    bucketARNPrefix + b.Name,
		}
	}

	result := ListAllMyBucketsResult{
		Xmlns: s3Namespace,
		Buckets: Buckets{
			Bucket: bucketInfos,
		},
		Owner: Owner{
			ID: ownerID,
		},
		ContinuationToken: continuationToken,
		Prefix:            req.prefix,
	}

	writeXMLResponse(w, result)
}

// CreateBucket handles PUT /{bucket} - create a bucket.
func (s *Service) CreateBucket(w http.ResponseWriter, r *http.Request) {
	bucket := r.PathValue("bucket")
	if !validBucketName(bucket) {
		writeS3Error(w, r, "InvalidBucketName", "The specified bucket is not valid.", http.StatusBadRequest)

		return
	}

	cfg, ok := decodeCreateBucketConfiguration(w, r)
	if !ok {
		return
	}

	tags, err := cfg.bucketTags()
	if err != nil {
		writeS3Error(w, r, errCodeInvalidTag, msgDuplicateTagKey, http.StatusBadRequest)

		return
	}

	if err := s.storage.CreateBucket(r.Context(), bucket); err != nil {
		if !s.repeatsDefaultRegionBucket(r.Context(), err, bucket, cfg.location()) {
			writeCreateBucketError(w, r, err)

			return
		}
	} else if err := s.setUpBucket(r.Context(), bucket, cfg.location(), tags); err != nil {
		writeBucketErrorOrInternal(w, r, err)

		return
	}

	w.Header().Set("Location", "/"+bucket)
	w.WriteHeader(http.StatusOK)
}

// repeatsDefaultRegionBucket reports whether err refuses to create again a
// bucket of the default region, which S3 answers as a success there and leaves
// the bucket as it is.
func (s *Service) repeatsDefaultRegionBucket(ctx context.Context, err error, bucket, location string) bool {
	var bucketErr *BucketError
	if !errors.As(err, &bucketErr) || bucketErr.Code != errCodeBucketAlreadyOwned || location != "" {
		return false
	}

	stored, err := s.storage.GetBucketLocation(ctx, bucket)

	return err == nil && stored == ""
}

// setUpBucket gives a bucket just created its location and tags.
func (s *Service) setUpBucket(ctx context.Context, bucket, location string, tags map[string]string) error {
	if location != "" {
		if err := s.storage.SetBucketLocation(ctx, bucket, location); err != nil {
			return fmt.Errorf("set bucket location: %w", err)
		}
	}

	if len(tags) > 0 {
		if err := s.storage.PutBucketTagging(ctx, bucket, tags); err != nil {
			return fmt.Errorf("tag bucket: %w", err)
		}
	}

	return nil
}

// writeCreateBucketError writes the response of a bucket that was not created.
func writeCreateBucketError(w http.ResponseWriter, r *http.Request, err error) {
	var bucketErr *BucketError
	if !errors.As(err, &bucketErr) {
		writeS3Error(w, r, "InternalError", "Internal server error", http.StatusInternalServerError)

		return
	}

	status := http.StatusBadRequest
	if bucketErr.Code == errCodeBucketAlreadyOwned {
		status = http.StatusConflict
	}

	writeS3Error(w, r, bucketErr.Code, bucketErr.Message, status)
}

// decodeCreateBucketConfiguration decodes the optional CreateBucket request
// body, writing a MalformedXML response and reporting ok=false when it cannot
// be parsed. It returns a nil configuration for the empty body most clients
// send, since only us-east-1 buckets without tags need one.
func decodeCreateBucketConfiguration(w http.ResponseWriter, r *http.Request) (*CreateBucketConfiguration, bool) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		writeS3Error(w, r, "InternalError", "Failed to read request body", http.StatusInternalServerError)

		return nil, false
	}

	if len(bytes.TrimSpace(body)) == 0 {
		return nil, true
	}

	var cfg CreateBucketConfiguration
	if err := xml.Unmarshal(body, &cfg); err != nil {
		writeS3Error(w, r, errCodeMalformedXML, "The XML you provided was not well-formed", http.StatusBadRequest)

		return nil, false
	}

	return &cfg, true
}

// bucketTags returns the TagSet of a decoded CreateBucket request body as a tag
// map, empty when no configuration or no tags were sent. It returns
// errDuplicateTagKey when a key repeats.
func (c *CreateBucketConfiguration) bucketTags() (map[string]string, error) {
	var tagList []Tag
	if c != nil {
		tagList = c.Tags.Tags
	}

	return tagMap(tagList)
}

// DeleteBucket handles DELETE /{bucket} - delete a bucket.
func (s *Service) DeleteBucket(w http.ResponseWriter, r *http.Request) {
	bucket := r.PathValue("bucket")
	if bucket == "" {
		writeS3Error(w, r, "InvalidBucketName", "The specified bucket is not valid.", http.StatusBadRequest)

		return
	}

	err := s.storage.DeleteBucket(r.Context(), bucket)
	if err != nil {
		var bucketErr *BucketError
		if errors.As(err, &bucketErr) {
			switch bucketErr.Code {
			case errCodeNoSuchBucket:
				writeS3Error(w, r, bucketErr.Code, bucketErr.Message, http.StatusNotFound)
			case "BucketNotEmpty":
				writeS3Error(w, r, bucketErr.Code, bucketErr.Message, http.StatusConflict)
			default:
				writeS3Error(w, r, bucketErr.Code, bucketErr.Message, http.StatusBadRequest)
			}

			return
		}

		writeS3Error(w, r, "InternalError", "Internal server error", http.StatusInternalServerError)

		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// HeadBucket handles HEAD /{bucket} - check bucket existence.
func (s *Service) HeadBucket(w http.ResponseWriter, r *http.Request) {
	bucket := r.PathValue("bucket")
	if bucket == "" {
		w.WriteHeader(http.StatusBadRequest)

		return
	}

	exists, err := s.storage.BucketExists(r.Context(), bucket)
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)

		return
	}

	if !exists {
		w.WriteHeader(http.StatusNotFound)

		return
	}

	w.WriteHeader(http.StatusOK)
}

// ListObjects handles GET /{bucket}?list-type=2 — the V2 listing API
// with continuation-token pagination.
//
//nolint:funlen // Pagination logic requires sequential query parameter handling.
func (s *Service) ListObjects(w http.ResponseWriter, r *http.Request) {
	bucket := r.PathValue("bucket")
	if bucket == "" {
		writeS3Error(w, r, "InvalidBucketName", "The specified bucket is not valid.", http.StatusBadRequest)

		return
	}

	q := r.URL.Query()
	prefix := q.Get("prefix")
	delimiter := q.Get("delimiter")
	startAfter := q.Get("start-after")
	continuationToken := q.Get("continuation-token")

	maxKeys, ok := countParam(w, r, "max-keys", maxKeysPerPage)
	if !ok {
		return
	}

	encoding, ok := requestedEncoding(w, r)
	if !ok {
		return
	}

	objects, commonPrefixes, err := s.storage.ListObjects(r.Context(), bucket, prefix, delimiter, fetchAllEntries)
	if err != nil {
		var bucketErr *BucketError
		if errors.As(err, &bucketErr) {
			writeS3Error(w, r, bucketErr.Code, bucketErr.Message, http.StatusNotFound)

			return
		}

		writeS3Error(w, r, "InternalError", "Internal server error", http.StatusInternalServerError)

		return
	}

	// Determine the effective start key. ContinuationToken takes
	// precedence over StartAfter (it is an opaque token whose value
	// is the last key from the previous page).
	startKey := startAfter
	if continuationToken != "" {
		startKey = continuationToken
	}

	objects, commonPrefixes, truncated, lastEntry := paginateListing(objects, commonPrefixes, startKey, min(maxKeys, maxKeysPerPage))

	contents := make([]ObjectInfo, len(objects))
	for i := range objects {
		contents[i] = ObjectInfo{
			Key:          objects[i].Key,
			LastModified: objects[i].LastModified.UTC().Format(timeFormatISO),
			ETag:         objects[i].ETag,
			Size:         objects[i].Size,
			StorageClass: cmp.Or(objects[i].StorageClass, storageClassStandard),
		}
	}

	prefixes := make([]CommonPrefix, len(commonPrefixes))
	for i, p := range commonPrefixes {
		prefixes[i] = CommonPrefix{Prefix: p}
	}

	var nextContinuationToken string
	if truncated {
		nextContinuationToken = lastEntry
	}

	result := ListBucketResult{
		Xmlns:                 s3Namespace,
		Name:                  bucket,
		Prefix:                prefix,
		Delimiter:             delimiter,
		KeyCount:              len(contents) + len(prefixes),
		MaxKeys:               maxKeys,
		IsTruncated:           truncated,
		Contents:              contents,
		CommonPrefixes:        prefixes,
		ContinuationToken:     continuationToken,
		NextContinuationToken: nextContinuationToken,
		StartAfter:            startAfter,
	}

	result.encodeKeys(encoding)
	writeXMLResponse(w, result)
}

// ListObjectsV1 handles GET /{bucket} (no list-type=2) — the legacy
// marker-based listing API. SDK v1, awscli's `aws s3 ls`, and a
// handful of non-AWS S3 clients still target it.
func (s *Service) ListObjectsV1(w http.ResponseWriter, r *http.Request) {
	bucket := r.PathValue("bucket")
	if bucket == "" {
		writeS3Error(w, r, "InvalidBucketName", "The specified bucket is not valid.", http.StatusBadRequest)

		return
	}

	q := r.URL.Query()
	params := parseListObjectsV1Params(q)

	maxKeys, ok := countParam(w, r, "max-keys", maxKeysPerPage)
	if !ok {
		return
	}

	params.maxKeys = maxKeys

	encoding, ok := requestedEncoding(w, r)
	if !ok {
		return
	}

	objects, commonPrefixes, err := s.storage.ListObjects(r.Context(), bucket, params.prefix, params.delimiter, fetchAllEntries)
	if err != nil {
		writeListObjectsV1Error(w, r, err)

		return
	}

	objects, commonPrefixes, truncated, lastEntry := paginateListing(objects, commonPrefixes, params.marker, min(maxKeys, maxKeysPerPage))

	result := buildListBucketResultV1(bucket, params, objects, commonPrefixes, truncated, lastEntry)
	result.encodeKeys(encoding)
	writeXMLResponse(w, result)
}

// listObjectsV1Params bundles the parsed query-string for a V1 list.
type listObjectsV1Params struct {
	prefix    string
	delimiter string
	marker    string
	maxKeys   int
}

func parseListObjectsV1Params(q map[string][]string) listObjectsV1Params {
	return listObjectsV1Params{
		prefix:    firstQueryValue(q, "prefix"),
		delimiter: firstQueryValue(q, "delimiter"),
		marker:    firstQueryValue(q, "marker"),
	}
}

func writeListObjectsV1Error(w http.ResponseWriter, r *http.Request, err error) {
	var bucketErr *BucketError
	if errors.As(err, &bucketErr) {
		writeS3Error(w, r, bucketErr.Code, bucketErr.Message, http.StatusNotFound)

		return
	}

	writeS3Error(w, r, "InternalError", "Internal server error", http.StatusInternalServerError)
}

func buildListBucketResultV1(bucket string, params listObjectsV1Params, objects []Object, commonPrefixes []string, truncated bool, lastEntry string) ListBucketResultV1 {
	contents := make([]ObjectInfo, len(objects))
	for i := range objects {
		contents[i] = ObjectInfo{
			Key:          objects[i].Key,
			LastModified: objects[i].LastModified.UTC().Format(timeFormatISO),
			ETag:         objects[i].ETag,
			Size:         objects[i].Size,
			StorageClass: cmp.Or(objects[i].StorageClass, storageClassStandard),
		}
	}

	prefixes := make([]CommonPrefix, len(commonPrefixes))
	for i, p := range commonPrefixes {
		prefixes[i] = CommonPrefix{Prefix: p}
	}

	var nextMarker string
	if truncated && params.delimiter != "" {
		nextMarker = lastEntry
	}

	return ListBucketResultV1{
		Xmlns:          s3Namespace,
		Name:           bucket,
		Prefix:         params.prefix,
		Marker:         params.marker,
		NextMarker:     nextMarker,
		MaxKeys:        params.maxKeys,
		Delimiter:      params.delimiter,
		IsTruncated:    truncated,
		Contents:       contents,
		CommonPrefixes: prefixes,
	}
}

// paginateListing pages keys and common prefixes together, as S3 does: both
// are merged in key order, everything up to and including marker (and every
// prefix that marker falls under) is skipped, and maxKeys counts both kinds.
// It returns the last entry of the page for use as the next marker/token.
func paginateListing(objects []Object, prefixes []string, marker string, maxKeys int) ([]Object, []string, bool, string) {
	objects = sliceObjectsAfterMarker(objects, marker)

	if marker != "" {
		kept := prefixes[:0:0]

		for _, p := range prefixes {
			if p > marker && !strings.HasPrefix(marker, p) {
				kept = append(kept, p)
			}
		}

		prefixes = kept
	}

	var (
		pageObjects  []Object
		pagePrefixes []string
		last         string
	)

	oi, pi := 0, 0
	for len(pageObjects)+len(pagePrefixes) < maxKeys && (oi < len(objects) || pi < len(prefixes)) {
		if pi >= len(prefixes) || (oi < len(objects) && objects[oi].Key < prefixes[pi]) {
			pageObjects = append(pageObjects, objects[oi])
			last = objects[oi].Key
			oi++

			continue
		}

		pagePrefixes = append(pagePrefixes, prefixes[pi])
		last = prefixes[pi]
		pi++
	}

	// A page of no entries has nothing to continue from.
	truncated := maxKeys > 0 && (oi < len(objects) || pi < len(prefixes))

	return pageObjects, pagePrefixes, truncated, last
}

// sliceObjectsAfterMarker drops every entry whose Key is <= marker,
// matching the V1 spec ("listing starts after the marker key").
func sliceObjectsAfterMarker(objects []Object, marker string) []Object {
	if marker == "" {
		return objects
	}

	for i := range objects {
		if objects[i].Key > marker {
			return objects[i:]
		}
	}

	return nil
}

// PutObject handles PUT /{bucket}/{key...} - upload an object.
func (s *Service) PutObject(w http.ResponseWriter, r *http.Request) {
	bucket, key := r.PathValue("bucket"), r.PathValue("key")

	if bucket == "" {
		writeS3Error(w, r, "InvalidBucketName", "The specified bucket is not valid.", http.StatusBadRequest)

		return
	}

	if key == "" {
		writeS3Error(w, r, "InvalidArgument", "Invalid key", http.StatusBadRequest)

		return
	}

	cond, ok := resolvePutCondition(w, r)
	if !ok {
		return
	}

	// Refused before the object is stored, so that a bad tag set changes nothing.
	tags, err := parseTaggingHeader(r.Header.Get(taggingHeader))
	if err != nil {
		writeTagError(w, r, err)

		return
	}

	metadata, body, err := s.readUpload(r, bucket)
	if err != nil {
		handlePutObjectError(w, r, err)

		return
	}

	obj, err := s.storage.PutObjectIf(r.Context(), bucket, key, body, metadata, cond)
	if err != nil {
		handlePutObjectError(w, r, err)

		return
	}

	if len(tags) > 0 {
		_ = s.storage.PutObjectTagging(r.Context(), bucket, key, obj.VersionID, tags)
	}

	w.Header().Set("ETag", obj.ETag)

	if obj.VersionID != "" {
		w.Header().Set("x-amz-version-id", obj.VersionID)
	}

	w.WriteHeader(http.StatusOK)

	s.notifyObjectCreated(bucket, key, eventObjectCreatedPut, obj)
}

// readUpload returns the metadata a PutObject into bucket sets, and its data,
// which is held to the digests of the request.
func (s *Service) readUpload(r *http.Request, bucket string) (map[string]string, io.Reader, error) {
	metadata, err := extractObjectMetadata(r.Header)
	if err != nil {
		return nil, nil, err
	}

	s.resolveEncryptionMetadata(r.Context(), r.Header, bucket, metadata)

	body, err := checkedBody(r)
	if err != nil {
		return nil, nil, err
	}

	return metadata, body, nil
}

// CopyObject handles PUT /{bucket}/{key} with X-Amz-Copy-Source header.
//
//nolint:funlen // CopyObject keeps source-resolution, preconditions, put, version header, and event emission in one place.
func (s *Service) CopyObject(w http.ResponseWriter, r *http.Request) {
	dstBucket := r.PathValue("bucket")
	dstKey := r.PathValue("key")

	srcBucket, srcKey, srcVersionID := parseCopySource(r.Header.Get("X-Amz-Copy-Source"))
	if srcBucket == "" || srcKey == "" {
		writeS3Error(w, r, "InvalidArgument", "Invalid copy source", http.StatusBadRequest)

		return
	}

	srcObj, err := s.getCopySource(r.Context(), srcBucket, srcKey, srcVersionID)
	if err != nil {
		handleGetObjectError(w, r, err)

		return
	}

	if !evalCopySourcePreconditions(r.Header, srcObj.ETag, srcObj.LastModified) {
		writeS3Error(w, r, errCodePreconditionFailed, "At least one of the preconditions you specified did not hold.", http.StatusPreconditionFailed)

		return
	}

	metadata, err := copyObjectMetadata(r.Header, srcObj)
	if err != nil {
		handlePutObjectError(w, r, err)

		return
	}

	s.resolveEncryptionMetadata(r.Context(), r.Header, dstBucket, metadata)

	if srcBucket == dstBucket && srcKey == dstKey && srcVersionID == "" && !copyChangesObject(r.Header, srcObj, metadata) {
		writeS3Error(w, r, errCodeInvalidRequest, msgSelfCopy, http.StatusBadRequest)

		return
	}

	tags, err := copyObjectTags(r.Header, srcObj)
	if err != nil {
		writeTagError(w, r, err)

		return
	}

	dstObj, err := s.storage.PutObject(r.Context(), dstBucket, dstKey, bytes.NewReader(srcObj.Body), metadata)
	if err != nil {
		var bucketErr *BucketError
		if errors.As(err, &bucketErr) {
			writeS3Error(w, r, bucketErr.Code, bucketErr.Message, http.StatusNotFound)

			return
		}

		writeS3Error(w, r, "InternalError", "Internal server error", http.StatusInternalServerError)

		return
	}

	if err := s.storage.PutObjectTagging(r.Context(), dstBucket, dstKey, dstObj.VersionID, tags); err != nil {
		writeS3Error(w, r, "InternalError", "Internal server error", http.StatusInternalServerError)

		return
	}

	result := CopyObjectResult{
		ETag:         dstObj.ETag,
		LastModified: dstObj.LastModified.UTC().Format(timeFormatISO),
	}

	if srcVersionID != "" {
		w.Header().Set("x-amz-copy-source-version-id", srcVersionID)
	}

	writeXMLResponse(w, result)

	s.notifyObjectCreated(dstBucket, dstKey, eventObjectCreatedCopy, dstObj)
}

// msgSelfCopy refuses a copy of an object onto itself that would change nothing.
const msgSelfCopy = "This copy request is illegal because it is trying to copy an object to itself without " +
	"changing the object's metadata, storage class, website redirect location or encryption attributes."

// copyChangesObject reports whether a copy changes one of the attributes
// msgSelfCopy names: the request names one, or metadata holds an encryption src
// does not have, which the bucket default brought.
func copyChangesObject(header http.Header, src *Object, metadata map[string]string) bool {
	if strings.EqualFold(header.Get(metadataDirectiveHeader), metadataDirectiveReplace) {
		return true
	}

	for _, name := range []string{"X-Amz-Storage-Class", "X-Amz-Website-Redirect-Location", "X-Amz-Server-Side-Encryption", "X-Amz-Server-Side-Encryption-Customer-Algorithm"} {
		if header.Get(name) != "" {
			return true
		}
	}

	sse := metadata["x-amz-server-side-encryption"]

	return sse != "" && sse != src.ServerSideEncryption
}

// getCopySource retrieves the source object for a copy operation,
// handling version-specific requests when srcVersionID is non-empty.
func (s *Service) getCopySource(ctx context.Context, bucket, key, versionID string) (*Object, error) {
	if versionID != "" {
		obj, err := s.storage.GetObjectVersion(ctx, bucket, key, versionID)
		if err != nil {
			return nil, fmt.Errorf("get object version failed: %w", err)
		}

		return obj, nil
	}

	obj, err := s.storage.GetObject(ctx, bucket, key)
	if err != nil {
		return nil, fmt.Errorf("get object failed: %w", err)
	}

	return obj, nil
}

// extractObjectMetadata reads the metadata a request sets on an object into
// the map Storage takes.
func extractObjectMetadata(header http.Header) (map[string]string, error) {
	system, err := systemMetadataFromHeader(header)
	if err != nil {
		return nil, err
	}

	metadata := make(map[string]string)
	system.addTo(metadata)

	if ct := header.Get(contentTypeHeader); ct != "" {
		metadata[contentTypeHeader] = ct
	}

	for name, values := range header {
		if len(values) == 0 {
			continue
		}

		if metaKey, found := strings.CutPrefix(strings.ToLower(name), "x-amz-meta-"); found {
			metadata[metaKey] = values[0]
		}
	}

	if sse := header.Get("X-Amz-Server-Side-Encryption"); sse != "" {
		metadata["x-amz-server-side-encryption"] = sse
	}

	if sseKey := header.Get("X-Amz-Server-Side-Encryption-Aws-Kms-Key-Id"); sseKey != "" {
		metadata["x-amz-server-side-encryption-aws-kms-key-id"] = sseKey
	}

	return metadata, nil
}

// copyObjectMetadata returns the metadata of a copy of src, as the metadata
// directive of the request selects it.
func copyObjectMetadata(header http.Header, src *Object) (map[string]string, error) {
	switch strings.ToUpper(header.Get(metadataDirectiveHeader)) {
	case "", metadataDirectiveCopy:
		requested, err := systemMetadataFromHeader(header)
		if err != nil {
			return nil, err
		}

		// S3 takes the redirect location and the storage class of a copy from the request only.
		kept := src.SystemMetadata
		kept.WebsiteRedirectLocation, kept.StorageClass = requested.WebsiteRedirectLocation, requested.StorageClass

		metadata := cloneStringMap(src.Metadata)
		kept.addTo(metadata)

		return metadata, nil
	case metadataDirectiveReplace:
		return extractObjectMetadata(header)
	default:
		return nil, &ObjectError{Code: errCodeInvalidArgument, Message: "invalid metadata directive"}
	}
}

// resolveEncryptionMetadata sets an object's SSE following AWS semantics:
// request headers win, else the destination bucket's default encryption.
// Used by PutObject, CopyObject, and CreateMultipartUpload. For CopyObject,
// the source object's SSE is intentionally NOT inherited (issue #714 asks
// for "preservation", but AWS does not preserve SSE across copies).
func (s *Service) resolveEncryptionMetadata(ctx context.Context, header http.Header, dstBucket string, metadata map[string]string) {
	if sse := header.Get("X-Amz-Server-Side-Encryption"); sse != "" {
		metadata["x-amz-server-side-encryption"] = sse
		if key := header.Get("X-Amz-Server-Side-Encryption-Aws-Kms-Key-Id"); key != "" {
			metadata["x-amz-server-side-encryption-aws-kms-key-id"] = key
		}

		return
	}

	cfg, err := s.storage.GetBucketEncryption(ctx, dstBucket)
	if err != nil || cfg == nil || len(cfg.Rules) == 0 {
		return
	}

	rule := cfg.Rules[0]
	metadata["x-amz-server-side-encryption"] = rule.SSEAlgorithm

	if rule.KMSMasterKeyID != "" {
		metadata["x-amz-server-side-encryption-aws-kms-key-id"] = rule.KMSMasterKeyID
	}
}

func copyObjectTags(header http.Header, src *Object) (map[string]string, error) {
	switch strings.ToUpper(header.Get(taggingDirectiveHeader)) {
	case "", taggingDirectiveCopy:
		return cloneStringMap(src.Tags), nil
	case taggingDirectiveReplace:
		return parseTaggingHeader(header.Get(taggingHeader))
	default:
		return nil, errors.New("invalid tagging directive")
	}
}

func cloneStringMap(src map[string]string) map[string]string {
	dst := make(map[string]string, len(src))
	for k, v := range src {
		dst[k] = v
	}

	return dst
}

// parseCopySource parses the X-Amz-Copy-Source header value.
// Format: /bucket/key or bucket/key (URL-encoded).
func parseCopySource(source string) (bucket, key, versionID string) {
	// AWS accepts both plain ("bucket/key") and URL-encoded
	// ("bucket%2Fkey") forms. Decode first so a single split handles
	// both. PathUnescape (not QueryUnescape) preserves '+' which is a
	// valid S3 key character.
	if decoded, err := url.PathUnescape(source); err == nil {
		source = decoded
	}

	source = strings.TrimPrefix(source, "/")

	sourcePath, rawQuery, _ := strings.Cut(source, "?")

	idx := strings.IndexByte(sourcePath, '/')
	if idx < 0 {
		return "", "", ""
	}

	if values, err := url.ParseQuery(rawQuery); err == nil {
		versionID = values.Get("versionId")
	}

	return sourcePath[:idx], sourcePath[idx+1:], versionID
}

// GetObject handles GET /{bucket}/{key...} - download an object.
func (s *Service) GetObject(w http.ResponseWriter, r *http.Request) {
	bucket := r.PathValue("bucket")
	key := r.PathValue("key")

	if bucket == "" {
		writeS3Error(w, r, "InvalidBucketName", "The specified bucket is not valid.", http.StatusBadRequest)

		return
	}

	if key == "" {
		writeS3Error(w, r, "InvalidArgument", "Invalid key", http.StatusBadRequest)

		return
	}

	versionID := r.URL.Query().Get("versionId")

	var obj *Object

	var err error

	if versionID != "" {
		obj, err = s.storage.GetObjectVersion(r.Context(), bucket, key, versionID)
	} else {
		obj, err = s.storage.GetObject(r.Context(), bucket, key)
	}

	if err != nil {
		handleGetObjectError(w, r, err)

		return
	}

	switch evalGetObjectPreconditions(r.Header, obj.ETag, obj.LastModified) {
	case preconditionPass:
		// fall through to the normal response below
	case preconditionFailed:
		writeS3Error(w, r, errCodePreconditionFailed, "At least one of the preconditions you specified did not hold.", http.StatusPreconditionFailed)

		return
	case preconditionNotModified:
		writeNotModifiedResponse(w, obj)

		return
	}

	if rng := r.Header.Get("Range"); rng != "" {
		applyResponseHeaderOverrides(w, r.URL.Query())
		writeRangeOrFull(w, r, obj, rng)

		return
	}

	applyResponseHeaderOverrides(w, r.URL.Query())
	writeObjectResponse(w, obj)
}

// writeRangeOrFull serves a 206 Partial Content slice when the Range
// is satisfiable, a 416 Requested Range Not Satisfiable when the spec
// is well-formed but unsatisfiable, and falls through to a full 200
// when the unit isn't bytes (RFC 9110 §14.1.3 lets the server treat
// an unknown range unit as if the header were absent).
func writeRangeOrFull(w http.ResponseWriter, r *http.Request, obj *Object, rangeHeader string) {
	if !strings.HasPrefix(rangeHeader, "bytes=") {
		writeObjectResponse(w, obj)

		return
	}

	start, end, ok := parseByteRange(rangeHeader, obj.Size)
	if !ok {
		w.Header().Set("Content-Range", "bytes */"+strconv.FormatInt(obj.Size, 10))
		writeS3Error(w, r, "InvalidRange",
			"The requested range is not satisfiable", http.StatusRequestedRangeNotSatisfiable)

		return
	}

	writePartialObjectResponse(w, obj, start, end)
}

// writePartialObjectResponse writes a 206 with the byte slice plus
// matching Content-Range / Content-Length / object metadata headers.
func writePartialObjectResponse(w http.ResponseWriter, obj *Object, start, end int64) {
	length := end - start + 1

	setIfAbsent(w, "Content-Type", obj.ContentType)
	obj.writeHeaders(w)
	w.Header().Set("Content-Length", strconv.FormatInt(length, 10))
	w.Header().Set("Content-Range",
		"bytes "+strconv.FormatInt(start, 10)+"-"+strconv.FormatInt(end, 10)+
			"/"+strconv.FormatInt(obj.Size, 10))
	w.Header().Set("Accept-Ranges", "bytes")
	w.Header().Set("ETag", obj.ETag)
	w.Header().Set("Last-Modified", obj.LastModified.UTC().Format(timeFormatHTTP))

	if obj.VersionID != "" {
		w.Header().Set("x-amz-version-id", obj.VersionID)
	}

	for k, v := range obj.Metadata {
		if k != contentTypeHeader {
			w.Header()["x-amz-meta-"+k] = []string{v}
		}
	}

	w.WriteHeader(http.StatusPartialContent)
	_, _ = w.Write(obj.Body[start : end+1])
}

// applyResponseHeaderOverrides honours the `response-*` query
// parameters S3 supports for presigned download URLs (mainly used to
// force `Content-Disposition: attachment; filename=...` on browser
// downloads). Overrides win over object metadata.
func applyResponseHeaderOverrides(w http.ResponseWriter, q map[string][]string) {
	overrides := map[string]string{
		"response-content-type":        "Content-Type",
		"response-content-disposition": "Content-Disposition",
		"response-cache-control":       "Cache-Control",
		"response-content-encoding":    "Content-Encoding",
		"response-content-language":    "Content-Language",
		"response-expires":             headerExpires,
	}

	for queryKey, headerName := range overrides {
		if v := firstQueryValue(q, queryKey); v != "" {
			w.Header().Set(headerName, v)
		}
	}
}

func firstQueryValue(q map[string][]string, key string) string {
	if v, ok := q[key]; ok && len(v) > 0 {
		return v[0]
	}

	return ""
}

// setIfAbsent sets a response header only when the caller hasn't
// already set it. Used so that response-header overrides set by
// presigned-URL query parameters survive the default header writers.
func setIfAbsent(w http.ResponseWriter, name, value string) {
	if w.Header().Get(name) == "" {
		w.Header().Set(name, value)
	}
}

// writeNotModifiedResponse writes a 304 with the ETag and
// Last-Modified of the object so the cache can re-pin its entry per
// RFC 9111 §4.3.4. No body, no Content-Length.
//
// Cache-Control and Expires are those of the 200, as RFC 9110 §15.4.5 requires.
func writeNotModifiedResponse(w http.ResponseWriter, obj *Object) {
	if obj.CacheControl != "" {
		w.Header().Set("Cache-Control", obj.CacheControl)
	}

	if obj.Expires != "" {
		w.Header().Set("Expires", obj.Expires)
	}

	w.Header().Set("ETag", obj.ETag)
	w.Header().Set("Last-Modified", obj.LastModified.UTC().Format(timeFormatHTTP))
	w.WriteHeader(http.StatusNotModified)
}

// resolvePutCondition parses the If-Match / If-None-Match headers for
// PutObject/CompleteMultipartUpload. If they're malformed (S3 only
// supports `If-None-Match: *` on writes), it writes the 501
// NotImplemented response itself and returns ok=false so the caller
// returns immediately without touching storage.
func resolvePutCondition(w http.ResponseWriter, r *http.Request) (PutCondition, bool) {
	cond, ok := parsePutCondition(r.Header)
	if !ok {
		writeS3Error(w, r, "NotImplemented", "A header you provided implies functionality that is not implemented", http.StatusNotImplemented)
	}

	return cond, ok
}

// handlePutObjectError maps errors from PutObjectIf to their S3 HTTP
// response: a failed precondition (*ObjectError, see checkPutCondition)
// keeps its Code and maps to 412/404 via objectErrorStatus, everything
// else is the same NoSuchBucket/InternalError handling PutObject always had.
func handlePutObjectError(w http.ResponseWriter, r *http.Request, err error) {
	var objErr *ObjectError
	if errors.As(err, &objErr) {
		writeS3Error(w, r, objErr.Code, objErr.Message, objectErrorStatus(objErr.Code))

		return
	}

	var bucketErr *BucketError
	if errors.As(err, &bucketErr) {
		writeS3Error(w, r, bucketErr.Code, bucketErr.Message, http.StatusNotFound)

		return
	}

	writeS3Error(w, r, "InternalError", "Internal server error", http.StatusInternalServerError)
}

// handleGetObjectError handles errors from GetObject/GetObjectVersion.
func handleGetObjectError(w http.ResponseWriter, r *http.Request, err error) {
	var bucketErr *BucketError
	if errors.As(err, &bucketErr) {
		writeS3Error(w, r, bucketErr.Code, bucketErr.Message, http.StatusNotFound)

		return
	}

	var objErr *ObjectError
	if errors.As(err, &objErr) {
		status := http.StatusNotFound

		// The requested version is a delete marker.
		if objErr.Code == errCodeMethodNotAllowed {
			status = http.StatusMethodNotAllowed

			w.Header().Set("x-amz-delete-marker", "true")
			w.Header().Set("Last-Modified", objErr.LastModified.UTC().Format(timeFormatHTTP))
		}

		writeS3Error(w, r, objErr.Code, objErr.Message, status)

		return
	}

	writeS3Error(w, r, "InternalError", "Internal server error", http.StatusInternalServerError)
}

// writeObjectResponse writes the object response with headers and body.
// Pre-existing header values (e.g. set by applyResponseHeaderOverrides
// for presigned response-* overrides) are preserved.
func writeObjectResponse(w http.ResponseWriter, obj *Object) {
	setIfAbsent(w, "Content-Type", obj.ContentType)
	obj.writeHeaders(w)
	w.Header().Set("Content-Length", strconv.FormatInt(obj.Size, 10))
	w.Header().Set("ETag", obj.ETag)
	w.Header().Set("Last-Modified", obj.LastModified.UTC().Format(timeFormatHTTP))
	w.Header().Set("Accept-Ranges", "bytes")

	if obj.VersionID != "" {
		w.Header().Set("x-amz-version-id", obj.VersionID)
	}

	for k, v := range obj.Metadata {
		if k != contentTypeHeader {
			w.Header()["x-amz-meta-"+k] = []string{v}
		}
	}

	if obj.ServerSideEncryption != "" {
		w.Header().Set("x-amz-server-side-encryption", obj.ServerSideEncryption)
	}

	if obj.SSEKMSKeyID != "" {
		w.Header().Set("x-amz-server-side-encryption-aws-kms-key-id", obj.SSEKMSKeyID)
	}

	w.WriteHeader(http.StatusOK)

	_, _ = w.Write(obj.Body)
}

// DeleteObject handles DELETE /{bucket}/{key...} - delete an object.
func (s *Service) DeleteObject(w http.ResponseWriter, r *http.Request) {
	bucket := r.PathValue("bucket")
	key := r.PathValue("key")

	if bucket == "" {
		writeS3Error(w, r, "InvalidBucketName", "The specified bucket is not valid.", http.StatusBadRequest)

		return
	}

	if key == "" {
		writeS3Error(w, r, "InvalidArgument", "Invalid key", http.StatusBadRequest)

		return
	}

	versionID := r.URL.Query().Get("versionId")

	var deleteMarker *Object

	var err error

	if versionID != "" {
		deleteMarker, err = s.storage.DeleteObjectVersion(r.Context(), bucket, key, versionID)
	} else {
		deleteMarker, err = s.storage.DeleteObject(r.Context(), bucket, key)
	}

	if err != nil {
		var bucketErr *BucketError
		if errors.As(err, &bucketErr) {
			writeS3Error(w, r, bucketErr.Code, bucketErr.Message, http.StatusNotFound)

			return
		}

		writeS3Error(w, r, "InternalError", "Internal server error", http.StatusInternalServerError)

		return
	}

	if deleteMarker != nil {
		if deleteMarker.VersionID != "" {
			w.Header().Set("x-amz-version-id", deleteMarker.VersionID)
		}

		if deleteMarker.IsDeleteMarker {
			w.Header().Set("x-amz-delete-marker", "true")
		}
	}

	w.WriteHeader(http.StatusNoContent)

	s.notifyObjectRemoved(bucket, key, versionID, deleteMarker)
}

// maxDeleteObjects is the number of keys one DeleteObjects request may name.
const maxDeleteObjects = 1000

// DeleteObjects handles POST /{bucket}?delete - delete multiple objects.
func (s *Service) DeleteObjects(w http.ResponseWriter, r *http.Request) {
	bucket := r.PathValue("bucket")

	if bucket == "" {
		writeS3Error(w, r, "InvalidBucketName", "The specified bucket is not valid.", http.StatusBadRequest)

		return
	}

	if !s.requireBucket(w, r, bucket) {
		return
	}

	req, err := readDeleteRequest(r)
	if err != nil {
		handlePutObjectError(w, r, err)

		return
	}

	result := DeleteResult{
		Xmlns: s3Namespace,
	}

	for _, obj := range req.Objects {
		s.deleteOneObject(r.Context(), bucket, obj, req.Quiet, &result)
	}

	writeXMLResponse(w, result)
}

// readDeleteRequest reads a DeleteObjects request, held to the digests it
// declares. One naming too many keys is refused as a whole, so that none of
// them is deleted.
func readDeleteRequest(r *http.Request) (*DeleteRequest, error) {
	body, err := checkedBody(r)
	if err != nil {
		return nil, err
	}

	var req DeleteRequest
	if err := decodeDocument(body, &req); err != nil {
		return nil, err
	}

	if len(req.Objects) > maxDeleteObjects {
		return nil, &ObjectError{Code: errCodeMalformedXML, Message: "The XML you provided was not well-formed"}
	}

	return &req, nil
}

// deleteOneObject processes a single object deletion for DeleteObjects.
func (s *Service) deleteOneObject(ctx context.Context, bucket string, obj DeleteObjectEntry, quiet bool, result *DeleteResult) {
	var deleteMarker *Object

	var err error

	if obj.VersionID != "" {
		deleteMarker, err = s.storage.DeleteObjectVersion(ctx, bucket, obj.Key, obj.VersionID)
	} else {
		deleteMarker, err = s.storage.DeleteObject(ctx, bucket, obj.Key)
	}

	if err != nil {
		var bucketErr *BucketError
		if errors.As(err, &bucketErr) {
			result.Errors = append(result.Errors, DeleteObjectError{
				Key: obj.Key, Code: bucketErr.Code, Message: bucketErr.Message, VersionID: obj.VersionID,
			})

			return
		}

		result.Errors = append(result.Errors, DeleteObjectError{
			Key: obj.Key, Code: "InternalError", Message: "Internal server error", VersionID: obj.VersionID,
		})

		return
	}

	s.notifyObjectRemoved(bucket, obj.Key, obj.VersionID, deleteMarker)

	if quiet {
		return
	}

	result.Deleted = append(result.Deleted, deletedObject(obj, deleteMarker))
}

// deletedObject is what DeleteObjects reports of the deletion of entry, of
// which the storage returned removed. It names a version only where the request
// did, a delete marker it wrote going by DeleteMarkerVersionId.
func deletedObject(entry DeleteObjectEntry, removed *Object) DeletedObject {
	deleted := DeletedObject{Key: entry.Key, VersionID: entry.VersionID}

	if removed != nil && removed.IsDeleteMarker {
		deleted.DeleteMarker = true
		deleted.DeleteMarkerVersionID = removed.VersionID
	}

	return deleted
}

// HeadObject handles HEAD /{bucket}/{key...} - get object metadata.
func (s *Service) HeadObject(w http.ResponseWriter, r *http.Request) {
	bucket := r.PathValue("bucket")
	key := r.PathValue("key")

	if bucket == "" || key == "" {
		w.WriteHeader(http.StatusBadRequest)

		return
	}

	var obj *Object

	var err error

	if versionID := r.URL.Query().Get("versionId"); versionID != "" {
		obj, err = s.storage.GetObjectVersion(r.Context(), bucket, key, versionID)
	} else {
		obj, err = s.storage.HeadObject(r.Context(), bucket, key)
	}

	if err != nil {
		writeHeadObjectError(w, err)

		return
	}

	if obj.VersionID != "" {
		w.Header().Set("x-amz-version-id", obj.VersionID)
	}

	// An object whose current version is a delete marker reads as deleted.
	if obj.IsDeleteMarker {
		w.Header().Set("x-amz-delete-marker", "true")
		w.WriteHeader(http.StatusNotFound)

		return
	}

	status, length, ok := applyHeadConditions(w, r.Header, obj)
	if !ok {
		return
	}

	applyResponseHeaderOverrides(w, r.URL.Query())
	setIfAbsent(w, "Content-Type", obj.ContentType)
	obj.writeHeaders(w)
	w.Header().Set("Content-Length", strconv.FormatInt(length, 10))
	w.Header().Set("ETag", obj.ETag)
	w.Header().Set("Last-Modified", obj.LastModified.UTC().Format(timeFormatHTTP))
	w.Header().Set("Accept-Ranges", "bytes")
	writeMetadataHeaders(w, obj)
	w.WriteHeader(status)
}

// writeMetadataHeaders sets the user metadata and encryption headers of obj.
func writeMetadataHeaders(w http.ResponseWriter, obj *Object) {
	for k, v := range obj.Metadata {
		if k != contentTypeHeader {
			w.Header()["x-amz-meta-"+k] = []string{v}
		}
	}

	if obj.ServerSideEncryption != "" {
		w.Header().Set("x-amz-server-side-encryption", obj.ServerSideEncryption)
	}

	if obj.SSEKMSKeyID != "" {
		w.Header().Set("x-amz-server-side-encryption-aws-kms-key-id", obj.SSEKMSKeyID)
	}
}

// applyHeadConditions evaluates the conditions and the Range of a HeadObject as
// GetObject does, and returns the status and Content-Length of the response.
// Where the request is not to be answered with the object it writes the response
// and returns ok=false.
func applyHeadConditions(w http.ResponseWriter, header http.Header, obj *Object) (status int, length int64, ok bool) {
	switch evalGetObjectPreconditions(header, obj.ETag, obj.LastModified) {
	case preconditionPass:
		// fall through to the range below
	case preconditionFailed:
		w.WriteHeader(http.StatusPreconditionFailed)

		return 0, 0, false
	case preconditionNotModified:
		writeNotModifiedResponse(w, obj)

		return 0, 0, false
	}

	rng, size := header.Get("Range"), obj.Size
	if !strings.HasPrefix(rng, "bytes=") {
		return http.StatusOK, size, true
	}

	start, end, ok := parseByteRange(rng, size)
	if !ok {
		w.Header().Set("Content-Range", "bytes */"+strconv.FormatInt(size, 10))
		w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)

		return 0, 0, false
	}

	w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, size))

	return http.StatusPartialContent, end - start + 1, true
}

// writeHeadObjectError writes the response of a failed HeadObject, which has no
// body.
func writeHeadObjectError(w http.ResponseWriter, err error) {
	var bucketErr *BucketError

	var objErr *ObjectError

	switch {
	case errors.As(err, &objErr) && objErr.Code == errCodeMethodNotAllowed:
		// The requested version is a delete marker.
		w.Header().Set("x-amz-delete-marker", "true")
		w.Header().Set("Last-Modified", objErr.LastModified.UTC().Format(timeFormatHTTP))
		w.WriteHeader(http.StatusMethodNotAllowed)
	case objErr != nil || errors.As(err, &bucketErr):
		w.WriteHeader(http.StatusNotFound)
	default:
		w.WriteHeader(http.StatusInternalServerError)
	}
}

// PutBucketVersioning handles PUT /{bucket}?versioning - set bucket versioning.
func (s *Service) PutBucketVersioning(w http.ResponseWriter, r *http.Request) {
	bucket := r.PathValue("bucket")
	if bucket == "" {
		writeS3Error(w, r, "InvalidBucketName", "The specified bucket is not valid.", http.StatusBadRequest)

		return
	}

	var config VersioningConfiguration
	if err := xml.NewDecoder(r.Body).Decode(&config); err != nil {
		writeS3Error(w, r, errCodeMalformedXML, "The XML you provided was not well-formed", http.StatusBadRequest)

		return
	}

	err := s.storage.PutBucketVersioning(r.Context(), bucket, config.Status)
	if err != nil {
		var bucketErr *BucketError
		if errors.As(err, &bucketErr) {
			writeS3Error(w, r, bucketErr.Code, bucketErr.Message, http.StatusNotFound)

			return
		}

		writeS3Error(w, r, "InternalError", "Internal server error", http.StatusInternalServerError)

		return
	}

	w.WriteHeader(http.StatusOK)
}

// GetBucketVersioning handles GET /{bucket}?versioning - get bucket versioning.
func (s *Service) GetBucketVersioning(w http.ResponseWriter, r *http.Request) {
	bucket := r.PathValue("bucket")
	if bucket == "" {
		writeS3Error(w, r, "InvalidBucketName", "The specified bucket is not valid.", http.StatusBadRequest)

		return
	}

	status, err := s.storage.GetBucketVersioning(r.Context(), bucket)
	if err != nil {
		var bucketErr *BucketError
		if errors.As(err, &bucketErr) {
			writeS3Error(w, r, bucketErr.Code, bucketErr.Message, http.StatusNotFound)

			return
		}

		writeS3Error(w, r, "InternalError", "Internal server error", http.StatusInternalServerError)

		return
	}

	result := VersioningConfiguration{
		Xmlns:  s3Namespace,
		Status: status,
	}

	writeXMLResponse(w, result)
}

// ListObjectVersions handles GET /{bucket}?versions - list object versions.
func (s *Service) ListObjectVersions(w http.ResponseWriter, r *http.Request) {
	bucket := r.PathValue("bucket")
	if bucket == "" {
		writeS3Error(w, r, "InvalidBucketName", "The specified bucket is not valid.", http.StatusBadRequest)

		return
	}

	query := r.URL.Query()
	prefix, delimiter := query.Get("prefix"), query.Get("delimiter")
	keyMarker, versionIDMarker := query.Get("key-marker"), query.Get("version-id-marker")

	maxKeys, ok := countParam(w, r, "max-keys", maxKeysPerPage)
	if !ok {
		return
	}

	if keyMarker == "" && versionIDMarker != "" {
		writeS3Error(w, r, errCodeInvalidArgument, msgVersionMarkerWithoutKey, http.StatusBadRequest)

		return
	}

	encoding, ok := requestedEncoding(w, r)
	if !ok {
		return
	}

	objects, commonPrefixes, err := s.storage.ListObjectVersions(r.Context(), bucket, prefix, delimiter, fetchAllEntries)
	if err != nil {
		handleListVersionsError(w, r, err)

		return
	}

	result := versionPage(objects, commonPrefixes, keyMarker, versionIDMarker, min(maxKeys, maxKeysPerPage))
	result.Xmlns = s3Namespace
	result.Name = bucket
	result.Prefix = prefix
	result.Delimiter = delimiter
	result.MaxKeys = maxKeys
	result.encodeKeys(encoding)

	writeXMLResponse(w, result)
}

// versionPage returns the page of up to size entries that follows the markers,
// of every version and common prefix there is to list.
func versionPage(all []Object, prefixes []string, keyMarker, versionIDMarker string, size int) ListVersionsResult {
	rest, continued := versionsAfter(all, keyMarker, versionIDMarker)
	prefixes = slices.DeleteFunc(prefixes, func(p string) bool { return p <= keyMarker })

	page, pagePrefixes, truncated, last := paginateListing(rest, prefixes, "", size)
	versions, deleteMarkers := separateVersionsAndDeleteMarkers(page)

	// The first entry of a key on a page is its latest only if none came before.
	if continued {
		for i := range versions {
			versions[i].IsLatest = versions[i].IsLatest && versions[i].Key != keyMarker
		}

		for i := range deleteMarkers {
			deleteMarkers[i].IsLatest = deleteMarkers[i].IsLatest && deleteMarkers[i].Key != keyMarker
		}
	}

	result := ListVersionsResult{
		KeyMarker:       keyMarker,
		VersionIDMarker: versionIDMarker,
		IsTruncated:     truncated,
		Versions:        versions,
		DeleteMarkers:   deleteMarkers,
		CommonPrefixes:  toCommonPrefixes(pagePrefixes),
	}

	if !truncated {
		return result
	}

	result.NextKeyMarker = last

	if n := len(page); n > 0 && page[n-1].Key == last {
		result.NextVersionIDMarker = page[n-1].VersionID
	}

	return result
}

// handleListVersionsError handles errors from ListObjectVersions.
func handleListVersionsError(w http.ResponseWriter, r *http.Request, err error) {
	var bucketErr *BucketError
	if errors.As(err, &bucketErr) {
		writeS3Error(w, r, bucketErr.Code, bucketErr.Message, http.StatusNotFound)

		return
	}

	writeS3Error(w, r, "InternalError", "Internal server error", http.StatusInternalServerError)
}

// separateVersionsAndDeleteMarkers separates objects into versions and delete markers.
func separateVersionsAndDeleteMarkers(objects []Object) ([]ObjectVersionInfo, []DeleteMarkerInfo) {
	versions := make([]ObjectVersionInfo, 0, len(objects))
	deleteMarkers := make([]DeleteMarkerInfo, 0)

	for i := range objects {
		obj := &objects[i]
		isLatest := i == 0 || objects[i-1].Key != obj.Key

		if obj.IsDeleteMarker {
			deleteMarkers = append(deleteMarkers, toDeleteMarkerInfo(obj, isLatest))
		} else {
			versions = append(versions, toObjectVersionInfo(obj, isLatest))
		}
	}

	return versions, deleteMarkers
}

// toObjectVersionInfo converts an Object to ObjectVersionInfo.
func toObjectVersionInfo(obj *Object, isLatest bool) ObjectVersionInfo {
	return ObjectVersionInfo{
		Key:          obj.Key,
		VersionID:    obj.VersionID,
		IsLatest:     isLatest,
		LastModified: obj.LastModified.UTC().Format(timeFormatISO),
		ETag:         obj.ETag,
		Size:         obj.Size,
		StorageClass: cmp.Or(obj.StorageClass, storageClassStandard),
		Owner:        Owner{ID: ownerID},
	}
}

// toDeleteMarkerInfo converts an Object to DeleteMarkerInfo.
func toDeleteMarkerInfo(obj *Object, isLatest bool) DeleteMarkerInfo {
	return DeleteMarkerInfo{
		Key:          obj.Key,
		VersionID:    obj.VersionID,
		IsLatest:     isLatest,
		LastModified: obj.LastModified.UTC().Format(timeFormatISO),
		Owner:        Owner{ID: ownerID},
	}
}

// toCommonPrefixes converts string slice to CommonPrefix slice.
func toCommonPrefixes(prefixes []string) []CommonPrefix {
	result := make([]CommonPrefix, len(prefixes))
	for i, p := range prefixes {
		result[i] = CommonPrefix{Prefix: p}
	}

	return result
}

// handleBucketPut routes PUT /{bucket} requests based on query parameters.
func (s *Service) handleBucketPut(w http.ResponseWriter, r *http.Request) {
	if rejectUnserved(w, r, servedSubresources(bucketPutSubresources)) {
		return
	}

	if dispatchBucketSubresource(s, w, r, bucketPutSubresources) {
		return
	}

	s.CreateBucket(w, r)
}

// handleBucketDelete dispatches DELETE /{bucket} requests based on query parameters.
func (s *Service) handleBucketDelete(w http.ResponseWriter, r *http.Request) {
	if rejectUnserved(w, r, servedSubresources(bucketDeleteSubresources)) {
		return
	}

	if dispatchBucketSubresource(s, w, r, bucketDeleteSubresources) {
		return
	}

	s.DeleteBucket(w, r)
}

// PutPublicAccessBlock handles PUT /{bucket}?publicAccessBlock.
func (s *Service) PutPublicAccessBlock(w http.ResponseWriter, r *http.Request) {
	bucket := r.PathValue("bucket")

	body, err := io.ReadAll(r.Body)
	if err != nil {
		writeS3Error(w, r, "InvalidRequest", "Failed to read request body", http.StatusBadRequest)

		return
	}

	var cfg PublicAccessBlockConfiguration
	if err := xml.Unmarshal(body, &cfg); err != nil {
		writeS3Error(w, r, errCodeMalformedXML, "The request body is malformed XML", http.StatusBadRequest)

		return
	}

	if err := s.storage.PutPublicAccessBlock(r.Context(), bucket, PublicAccessBlockConfig{
		BlockPublicAcls:       cfg.BlockPublicAcls,
		IgnorePublicAcls:      cfg.IgnorePublicAcls,
		BlockPublicPolicy:     cfg.BlockPublicPolicy,
		RestrictPublicBuckets: cfg.RestrictPublicBuckets,
	}); err != nil {
		writeBucketErrorOrInternal(w, r, err)

		return
	}

	w.WriteHeader(http.StatusOK)
}

// GetPublicAccessBlock handles GET /{bucket}?publicAccessBlock.
func (s *Service) GetPublicAccessBlock(w http.ResponseWriter, r *http.Request) {
	bucket := r.PathValue("bucket")

	cfg, err := s.storage.GetPublicAccessBlock(r.Context(), bucket)
	if err != nil {
		writeBucketErrorOrInternal(w, r, err)

		return
	}

	writeXMLResponse(w, PublicAccessBlockConfiguration{
		Xmlns:                 s3Namespace,
		BlockPublicAcls:       cfg.BlockPublicAcls,
		IgnorePublicAcls:      cfg.IgnorePublicAcls,
		BlockPublicPolicy:     cfg.BlockPublicPolicy,
		RestrictPublicBuckets: cfg.RestrictPublicBuckets,
	})
}

// DeletePublicAccessBlock handles DELETE /{bucket}?publicAccessBlock.
func (s *Service) DeletePublicAccessBlock(w http.ResponseWriter, r *http.Request) {
	bucket := r.PathValue("bucket")

	if err := s.storage.DeletePublicAccessBlock(r.Context(), bucket); err != nil {
		writeBucketErrorOrInternal(w, r, err)

		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// PutBucketEncryption handles PUT /{bucket}?encryption.
func (s *Service) PutBucketEncryption(w http.ResponseWriter, r *http.Request) {
	bucket := r.PathValue("bucket")

	body, err := io.ReadAll(r.Body)
	if err != nil {
		writeS3Error(w, r, "InvalidRequest", "Failed to read request body", http.StatusBadRequest)

		return
	}

	var cfg ServerSideEncryptionConfiguration
	if err := xml.Unmarshal(body, &cfg); err != nil {
		writeS3Error(w, r, errCodeMalformedXML, "The request body is malformed XML", http.StatusBadRequest)

		return
	}

	rules := make([]ServerSideEncryptionRule, 0, len(cfg.Rules))

	for _, rule := range cfg.Rules {
		stored := ServerSideEncryptionRule{BucketKeyEnabled: rule.BucketKeyEnabled}
		if rule.ApplyServerSideEncryptionByDefault != nil {
			stored.SSEAlgorithm = rule.ApplyServerSideEncryptionByDefault.SSEAlgorithm
			stored.KMSMasterKeyID = rule.ApplyServerSideEncryptionByDefault.KMSMasterKeyID
		}

		rules = append(rules, stored)
	}

	if err := s.storage.PutBucketEncryption(r.Context(), bucket, ServerSideEncryptionConfig{Rules: rules}); err != nil {
		writeBucketErrorOrInternal(w, r, err)

		return
	}

	w.WriteHeader(http.StatusOK)
}

// GetBucketEncryption handles GET /{bucket}?encryption.
func (s *Service) GetBucketEncryption(w http.ResponseWriter, r *http.Request) {
	bucket := r.PathValue("bucket")

	cfg, err := s.storage.GetBucketEncryption(r.Context(), bucket)
	if err != nil {
		writeBucketErrorOrInternal(w, r, err)

		return
	}

	xmlRules := make([]ServerSideEncryptionRuleX, 0, len(cfg.Rules))

	for _, rule := range cfg.Rules {
		xmlRule := ServerSideEncryptionRuleX{BucketKeyEnabled: rule.BucketKeyEnabled}
		if rule.SSEAlgorithm != "" {
			xmlRule.ApplyServerSideEncryptionByDefault = &ApplyServerSideEncryptionByDefault{
				SSEAlgorithm:   rule.SSEAlgorithm,
				KMSMasterKeyID: rule.KMSMasterKeyID,
			}
		}

		xmlRules = append(xmlRules, xmlRule)
	}

	writeXMLResponse(w, ServerSideEncryptionConfiguration{
		Xmlns: s3Namespace,
		Rules: xmlRules,
	})
}

// PutBucketLogging handles PUT /{bucket}?logging. Body is the AWS
// BucketLoggingStatus XML; an empty / missing LoggingEnabled element
// disables logging on the bucket. terraform aws_s3_bucket_logging is
// the primary caller.
func (s *Service) PutBucketLogging(w http.ResponseWriter, r *http.Request) {
	bucket := r.PathValue("bucket")

	body, err := io.ReadAll(r.Body)
	if err != nil {
		writeS3Error(w, r, "InvalidRequest", "Failed to read request body", http.StatusBadRequest)

		return
	}

	var status BucketLoggingStatus
	if len(body) > 0 {
		if err := xml.Unmarshal(body, &status); err != nil {
			writeS3Error(w, r, errCodeMalformedXML, "Failed to parse BucketLoggingStatus", http.StatusBadRequest)

			return
		}
	}

	cfg := BucketLoggingConfig{}
	if status.LoggingEnabled != nil {
		cfg.TargetBucket = status.LoggingEnabled.TargetBucket
		cfg.TargetPrefix = status.LoggingEnabled.TargetPrefix
	}

	if err := s.storage.PutBucketLogging(r.Context(), bucket, cfg); err != nil {
		writeBucketErrorOrInternal(w, r, err)

		return
	}

	w.WriteHeader(http.StatusOK)
}

// GetBucketLogging handles GET /{bucket}?logging. Returns the wire
// shape with LoggingEnabled present when configured, or an empty
// status element when not — matching real AWS behaviour. terraform
// reads this back to detect drift.
func (s *Service) GetBucketLogging(w http.ResponseWriter, r *http.Request) {
	bucket := r.PathValue("bucket")

	cfg, err := s.storage.GetBucketLogging(r.Context(), bucket)
	if err != nil {
		writeBucketErrorOrInternal(w, r, err)

		return
	}

	resp := BucketLoggingStatus{Xmlns: s3Namespace}
	if cfg != nil {
		resp.LoggingEnabled = &LoggingEnabledStatus{
			TargetBucket: cfg.TargetBucket,
			TargetPrefix: cfg.TargetPrefix,
		}
	}

	writeXMLResponse(w, resp)
}

// DeleteBucketEncryption handles DELETE /{bucket}?encryption.
func (s *Service) DeleteBucketEncryption(w http.ResponseWriter, r *http.Request) {
	bucket := r.PathValue("bucket")

	if err := s.storage.DeleteBucketEncryption(r.Context(), bucket); err != nil {
		writeBucketErrorOrInternal(w, r, err)

		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// PutBucketPolicy handles PUT /{bucket}?policy. The body is the
// raw JSON policy document — AWS treats it as opaque for storage,
// so we don't validate structure here. terraform aws_s3_bucket_policy
// is the primary caller.
func (s *Service) PutBucketPolicy(w http.ResponseWriter, r *http.Request) {
	bucket := r.PathValue("bucket")

	body, err := io.ReadAll(r.Body)
	if err != nil {
		writeS3Error(w, r, "InvalidArgument", "Failed to read request body", http.StatusBadRequest)

		return
	}

	if document := bytes.TrimSpace(body); !bytes.HasPrefix(document, []byte("{")) || !json.Valid(document) {
		writeS3Error(w, r, "MalformedPolicy", "Policies must be valid JSON and the first byte must be '{'", http.StatusBadRequest)

		return
	}

	if err := s.storage.PutBucketPolicy(r.Context(), bucket, string(body)); err != nil {
		writeBucketErrorOrInternal(w, r, err)

		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// GetBucketPolicy handles GET /{bucket}?policy. Returns the raw
// document as application/json (mirroring real S3) or NoSuchBucketPolicy
// when the bucket exists without a policy.
func (s *Service) GetBucketPolicy(w http.ResponseWriter, r *http.Request) {
	bucket := r.PathValue("bucket")

	doc, err := s.storage.GetBucketPolicy(r.Context(), bucket)
	if err != nil {
		writeBucketErrorOrInternal(w, r, err)

		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(doc))
}

// DeleteBucketPolicy handles DELETE /{bucket}?policy. AWS returns 204
// even when no policy was set, so a missing policy is not an error.
func (s *Service) DeleteBucketPolicy(w http.ResponseWriter, r *http.Request) {
	bucket := r.PathValue("bucket")

	if err := s.storage.DeleteBucketPolicy(r.Context(), bucket); err != nil {
		writeBucketErrorOrInternal(w, r, err)

		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// writeBucketErrorOrInternal maps a BucketError to its HTTP status code,
// falling back to 500 for non-bucket errors. Used by sub-resource handlers.
func writeBucketErrorOrInternal(w http.ResponseWriter, r *http.Request, err error) {
	var bucketErr *BucketError
	if errors.As(err, &bucketErr) {
		status := http.StatusBadRequest

		switch bucketErr.Code {
		case errCodeNoSuchBucket, "NoSuchPublicAccessBlockConfiguration", "ServerSideEncryptionConfigurationNotFoundError", "NoSuchBucketPolicy":
			status = http.StatusNotFound
		}

		writeS3Error(w, r, bucketErr.Code, bucketErr.Message, status)

		return
	}

	writeS3Error(w, r, "InternalError", "Internal server error", http.StatusInternalServerError)
}

// writeXMLResponse writes an XML response with HTTP 200 OK status.
func writeXMLResponse(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/xml")
	w.WriteHeader(http.StatusOK)

	_, _ = io.WriteString(w, xmlHeader)
	_ = xml.NewEncoder(w).Encode(v)
}

// writeS3Error writes an S3 error response.
func writeS3Error(w http.ResponseWriter, _ *http.Request, code, message string, status int) {
	writeS3ErrorResponse(w, status, &ErrorResponse{Code: code, Message: message})
}

// writeS3ErrorResponse writes errResp as an S3 XML error with a fresh RequestId.
func writeS3ErrorResponse(w http.ResponseWriter, status int, errResp *ErrorResponse) {
	errResp.RequestID = uuid.New().String()

	w.Header().Set("Content-Type", "application/xml")
	w.WriteHeader(status)

	_, _ = io.WriteString(w, xmlHeader)
	_ = xml.NewEncoder(w).Encode(errResp)
}

// isPresignedRequest checks if the request is a presigned URL request.
func isPresignedRequest(r *http.Request) bool {
	return r.URL.Query().Get("X-Amz-Signature") != ""
}

// checkPresignedURL validates presigned URL if present and writes error response if invalid.
// Returns true if the request should continue processing, false if an error was written.
func checkPresignedURL(w http.ResponseWriter, r *http.Request) bool {
	if !isPresignedRequest(r) {
		return true
	}

	if err := validatePresignedURL(r); err != nil {
		var presignErr *PresignedURLError
		if errors.As(err, &presignErr) {
			status := http.StatusForbidden
			// Parameters that cannot be used are a bad request, not a refusal.
			if presignErr.Code == errCodeAuthQueryParamsError {
				status = http.StatusBadRequest
			}

			writeS3Error(w, r, presignErr.Code, presignErr.Message, status)

			return false
		}

		writeS3Error(w, r, "InternalError", "Internal server error", http.StatusInternalServerError)

		return false
	}

	return true
}

// withPresignedCheck refuses a presigned URL that has expired before handler
// runs.
func withPresignedCheck(handler http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if checkPresignedURL(w, r) {
			handler(w, r)
		}
	}
}

// validatePresignedURL validates the presigned URL expiration.
// Returns nil if the URL is valid, or an error if expired.
func validatePresignedURL(r *http.Request) error {
	amzDate := r.URL.Query().Get("X-Amz-Date")
	if amzDate == "" {
		return &PresignedURLError{Code: errCodeAuthQueryParamsError, Message: "X-Amz-Date must be in the ISO8601 Long Format"}
	}

	expiresStr := r.URL.Query().Get("X-Amz-Expires")
	if expiresStr == "" {
		return &PresignedURLError{Code: errCodeAuthQueryParamsError, Message: "X-Amz-Expires must be provided"}
	}

	expires, err := strconv.ParseInt(expiresStr, 10, 64)
	if err != nil {
		return &PresignedURLError{Code: errCodeAuthQueryParamsError, Message: "X-Amz-Expires must be a number"}
	}

	if expires < 0 {
		return &PresignedURLError{Code: errCodeAuthQueryParamsError, Message: "X-Amz-Expires must be non-negative"}
	}

	// AWS allows max 7 days (604800 seconds) for presigned URLs
	const maxExpires = 604800
	if expires > maxExpires {
		return &PresignedURLError{Code: errCodeAuthQueryParamsError, Message: "X-Amz-Expires must be less than 604800 seconds"}
	}

	signTime, err := time.Parse("20060102T150405Z", amzDate)
	if err != nil {
		return &PresignedURLError{Code: errCodeAuthQueryParamsError, Message: "Invalid X-Amz-Date format"}
	}

	expirationTime := signTime.Add(time.Duration(expires) * time.Second)
	if time.Now().After(expirationTime) {
		return &PresignedURLError{Code: "AccessDenied", Message: "Request has expired"}
	}

	return nil
}

// PresignedURLError represents a presigned URL validation error.
type PresignedURLError struct {
	Code    string
	Message string
}

func (e *PresignedURLError) Error() string {
	return e.Code + ": " + e.Message
}

// Multipart Upload Handlers

// CreateMultipartUpload handles POST /{bucket}/{key}?uploads - initiate a multipart upload.
func (s *Service) CreateMultipartUpload(w http.ResponseWriter, r *http.Request) {
	bucket := r.PathValue("bucket")
	key := r.PathValue("key")

	if bucket == "" {
		writeS3Error(w, r, "InvalidBucketName", "The specified bucket is not valid.", http.StatusBadRequest)

		return
	}

	if key == "" {
		writeS3Error(w, r, "InvalidArgument", "Invalid key", http.StatusBadRequest)

		return
	}

	if _, err := parseTaggingHeader(r.Header.Get(taggingHeader)); err != nil {
		writeTagError(w, r, err)

		return
	}

	metadata, err := multipartMetadata(r.Header)
	if err != nil {
		handlePutObjectError(w, r, err)

		return
	}

	s.resolveEncryptionMetadata(r.Context(), r.Header, bucket, metadata)

	upload, err := s.storage.CreateMultipartUpload(r.Context(), bucket, key, metadata)
	if err != nil {
		var bucketErr *BucketError
		if errors.As(err, &bucketErr) {
			writeS3Error(w, r, bucketErr.Code, bucketErr.Message, http.StatusNotFound)

			return
		}

		writeS3Error(w, r, "InternalError", "Internal server error", http.StatusInternalServerError)

		return
	}

	result := InitiateMultipartUploadResult{
		Xmlns:    s3Namespace,
		Bucket:   bucket,
		Key:      key,
		UploadID: upload.UploadID,
	}

	writeXMLResponse(w, result)
}

// UploadPart handles PUT /{bucket}/{key}?partNumber={partNumber}&uploadId={uploadId} - upload a part.
func (s *Service) UploadPart(w http.ResponseWriter, r *http.Request) {
	bucket := r.PathValue("bucket")
	key := r.PathValue("key")

	if bucket == "" {
		writeS3Error(w, r, "InvalidBucketName", "The specified bucket is not valid.", http.StatusBadRequest)

		return
	}

	if key == "" {
		writeS3Error(w, r, "InvalidArgument", "Invalid key", http.StatusBadRequest)

		return
	}

	uploadID := r.URL.Query().Get("uploadId")
	if uploadID == "" {
		writeS3Error(w, r, "InvalidArgument", "uploadId is required", http.StatusBadRequest)

		return
	}

	partNumberStr := r.URL.Query().Get("partNumber")
	partNumber, err := strconv.Atoi(partNumberStr)

	if err != nil || partNumber < 1 || partNumber > 10000 {
		writeS3Error(w, r, "InvalidArgument", "Invalid partNumber", http.StatusBadRequest)

		return
	}

	body, err := checkedBody(r)
	if err != nil {
		handleMultipartError(w, r, err)

		return
	}

	part, err := s.storage.UploadPart(r.Context(), bucket, key, uploadID, partNumber, body)
	if err != nil {
		handleMultipartError(w, r, err)

		return
	}

	w.Header().Set("ETag", part.ETag)
	w.WriteHeader(http.StatusOK)
}

// UploadPartCopy handles
//
//	PUT /{bucket}/{key}?partNumber=N&uploadId=...
//	X-Amz-Copy-Source: /<srcBucket>/<srcKey>
//	X-Amz-Copy-Source-Range: bytes=START-END   (optional)
//
// — copies bytes from an existing object into a part of an in-progress
// multipart upload, without the client having to re-upload the data.
//
// Cross-bucket copy is supported. Source object must already exist.
// If `X-Amz-Copy-Source-Range` is absent, the whole source is copied.
func (s *Service) UploadPartCopy(w http.ResponseWriter, r *http.Request) {
	dstBucket := r.PathValue("bucket")
	dstKey := r.PathValue("key")

	uploadID := r.URL.Query().Get("uploadId")
	if uploadID == "" {
		writeS3Error(w, r, "InvalidArgument", "uploadId is required", http.StatusBadRequest)

		return
	}

	partNumber, err := strconv.Atoi(r.URL.Query().Get("partNumber"))
	if err != nil || partNumber < 1 || partNumber > 10000 {
		writeS3Error(w, r, "InvalidArgument", "Invalid partNumber", http.StatusBadRequest)

		return
	}

	srcBucket, srcKey, srcVersionID := parseCopySource(r.Header.Get("X-Amz-Copy-Source"))
	if srcBucket == "" || srcKey == "" {
		writeS3Error(w, r, "InvalidArgument", "Invalid copy source", http.StatusBadRequest)

		return
	}

	copyRange, err := parseCopySourceRange(r.Header.Get("X-Amz-Copy-Source-Range"))
	if err != nil {
		writeS3Error(w, r, "InvalidArgument", err.Error(), http.StatusBadRequest)

		return
	}

	if !s.copySourceConditionsHold(w, r, srcBucket, srcKey, srcVersionID) {
		return
	}

	part, err := s.storage.UploadPartCopy(r.Context(), dstBucket, dstKey, uploadID, partNumber, srcBucket, srcKey, srcVersionID, copyRange)
	if err != nil {
		handleMultipartError(w, r, err)

		return
	}

	result := CopyPartResult{
		Xmlns:        s3Namespace,
		LastModified: part.LastModified.UTC().Format(timeFormatISO),
		ETag:         part.ETag,
	}

	if srcVersionID != "" {
		w.Header().Set("x-amz-copy-source-version-id", srcVersionID)
	}

	writeXMLResponse(w, result)
}

// copySourceConditionsHold reports whether the source of a copy meets the
// x-amz-copy-source-if- headers of the request. Where it does not, or cannot be
// read, it writes the error response. A request without them reads nothing.
func (s *Service) copySourceConditionsHold(w http.ResponseWriter, r *http.Request, bucket, key, versionID string) bool {
	conditional := false

	for name := range r.Header {
		conditional = conditional || strings.HasPrefix(name, "X-Amz-Copy-Source-If-")
	}

	if !conditional {
		return true
	}

	src, err := s.getCopySource(r.Context(), bucket, key, versionID)
	if err != nil {
		handleGetObjectError(w, r, err)

		return false
	}

	if !evalCopySourcePreconditions(r.Header, src.ETag, src.LastModified) {
		writeS3Error(w, r, errCodePreconditionFailed, "At least one of the preconditions you specified did not hold.", http.StatusPreconditionFailed)

		return false
	}

	return true
}

// parseCopySourceRange parses an `X-Amz-Copy-Source-Range: bytes=START-END`
// header. Returns (nil, nil) when absent. Suffix / open-ended forms are
// not allowed by S3 for UploadPartCopy — only closed ranges.
func parseCopySourceRange(header string) (*CopyRange, error) {
	if header == "" {
		return nil, nil //nolint:nilnil // absent header is the "copy whole source" sentinel
	}

	spec, ok := strings.CutPrefix(header, "bytes=")
	if !ok {
		return nil, fmt.Errorf("X-Amz-Copy-Source-Range must use bytes unit")
	}

	dash := strings.IndexByte(spec, '-')
	if dash <= 0 || dash == len(spec)-1 {
		return nil, fmt.Errorf("X-Amz-Copy-Source-Range requires both START and END (closed range)")
	}

	start, err1 := strconv.ParseInt(strings.TrimSpace(spec[:dash]), 10, 64)
	end, err2 := strconv.ParseInt(strings.TrimSpace(spec[dash+1:]), 10, 64)

	if err1 != nil || err2 != nil || start < 0 || end < start {
		return nil, fmt.Errorf("X-Amz-Copy-Source-Range has invalid byte range")
	}

	return &CopyRange{Start: start, End: end}, nil
}

// CompleteMultipartUpload handles POST /{bucket}/{key}?uploadId={uploadId} - complete a multipart upload.
func (s *Service) CompleteMultipartUpload(w http.ResponseWriter, r *http.Request) {
	bucket := r.PathValue("bucket")
	key := r.PathValue("key")

	if bucket == "" {
		writeS3Error(w, r, "InvalidBucketName", "The specified bucket is not valid.", http.StatusBadRequest)

		return
	}

	if key == "" {
		writeS3Error(w, r, "InvalidArgument", "Invalid key", http.StatusBadRequest)

		return
	}

	uploadID := r.URL.Query().Get("uploadId")
	if uploadID == "" {
		writeS3Error(w, r, "InvalidArgument", "uploadId is required", http.StatusBadRequest)

		return
	}

	req, checksum, err := readCompleteRequest(r)
	if err != nil {
		handleMultipartError(w, r, err)

		return
	}

	cond, ok := resolvePutCondition(w, r)
	if !ok {
		return
	}

	cond.Checksum = checksum

	obj, err := s.storage.CompleteMultipartUploadIf(r.Context(), bucket, key, uploadID, req.Parts, cond)
	if err != nil {
		handleMultipartError(w, r, err)

		return
	}

	result := CompleteMultipartUploadResult{
		Xmlns:    s3Namespace,
		Location: objectLocation(r, bucket, key),
		Bucket:   bucket,
		Key:      key,
		ETag:     obj.ETag,
	}

	if obj.VersionID != "" {
		w.Header().Set("x-amz-version-id", obj.VersionID)
	}

	writeXMLResponse(w, result)

	s.notifyObjectCreated(bucket, key, eventObjectCreatedCMU, obj)
}

// objectLocation returns the URL of an object, in the style r addresses its
// bucket in.
func objectLocation(r *http.Request, bucket, key string) string {
	location := url.URL{Scheme: "http", Host: r.Host, Path: "/" + bucket + "/" + key}

	if r.TLS != nil {
		location.Scheme = "https"
	}

	if strings.HasPrefix(r.Host, bucket+".") {
		location.Path = "/" + key
	}

	return location.String()
}

// AbortMultipartUpload handles DELETE /{bucket}/{key}?uploadId={uploadId} - abort a multipart upload.
func (s *Service) AbortMultipartUpload(w http.ResponseWriter, r *http.Request) {
	bucket := r.PathValue("bucket")
	key := r.PathValue("key")

	if bucket == "" {
		writeS3Error(w, r, "InvalidBucketName", "The specified bucket is not valid.", http.StatusBadRequest)

		return
	}

	if key == "" {
		writeS3Error(w, r, "InvalidArgument", "Invalid key", http.StatusBadRequest)

		return
	}

	uploadID := r.URL.Query().Get("uploadId")
	if uploadID == "" {
		writeS3Error(w, r, "InvalidArgument", "uploadId is required", http.StatusBadRequest)

		return
	}

	err := s.storage.AbortMultipartUpload(r.Context(), bucket, key, uploadID)
	if err != nil {
		handleMultipartError(w, r, err)

		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// ListMultipartUploads handles GET /{bucket}?uploads - list in-progress multipart uploads.
func (s *Service) ListMultipartUploads(w http.ResponseWriter, r *http.Request) {
	bucket := r.PathValue("bucket")
	if bucket == "" {
		writeS3Error(w, r, "InvalidBucketName", "The specified bucket is not valid.", http.StatusBadRequest)

		return
	}

	maxUploads, ok := countParam(w, r, "max-uploads", maxUploadsPerPage)
	if !ok {
		return
	}

	values := r.URL.Query()
	query := uploadQuery{
		prefix:         values.Get("prefix"),
		delimiter:      values.Get("delimiter"),
		keyMarker:      values.Get("key-marker"),
		uploadIDMarker: values.Get("upload-id-marker"),
		size:           min(maxUploads, maxUploadsPerPage),
	}

	encoding, ok := requestedEncoding(w, r)
	if !ok {
		return
	}

	all, err := s.storage.ListMultipartUploads(r.Context(), bucket, query.prefix, fetchAllEntries)
	if err != nil {
		var bucketErr *BucketError
		if errors.As(err, &bucketErr) {
			writeS3Error(w, r, bucketErr.Code, bucketErr.Message, http.StatusNotFound)

			return
		}

		writeS3Error(w, r, "InternalError", "Internal server error", http.StatusInternalServerError)

		return
	}

	result := uploadPage(all, query)
	result.Bucket = bucket
	result.encodeKeys(encoding)

	writeXMLResponse(w, result)
}

// ListParts handles GET /{bucket}/{key}?uploadId={uploadId} - list parts of a multipart upload.
func (s *Service) ListParts(w http.ResponseWriter, r *http.Request) {
	bucket := r.PathValue("bucket")
	key := r.PathValue("key")

	if bucket == "" {
		writeS3Error(w, r, "InvalidBucketName", "The specified bucket is not valid.", http.StatusBadRequest)

		return
	}

	if key == "" {
		writeS3Error(w, r, "InvalidArgument", "Invalid key", http.StatusBadRequest)

		return
	}

	uploadID := r.URL.Query().Get("uploadId")
	if uploadID == "" {
		writeS3Error(w, r, "InvalidArgument", "uploadId is required", http.StatusBadRequest)

		return
	}

	maxParts, marker, ok := readPartsPageParams(w, r)
	if !ok {
		return
	}

	all, err := s.storage.ListParts(r.Context(), bucket, key, uploadID, fetchAllEntries)
	if err != nil {
		handleMultipartError(w, r, err)

		return
	}

	after := sort.Search(len(all), func(i int) bool { return all[i].PartNumber > marker })
	parts, truncated := firstPage(all[after:], maxParts)

	result := ListPartsResult{
		Xmlns:            s3Namespace,
		Bucket:           bucket,
		Key:              key,
		UploadID:         uploadID,
		PartNumberMarker: marker,
		MaxParts:         maxParts,
		IsTruncated:      truncated,
		Parts:            toPartInfos(parts),
	}

	// S3 names the last part of every page, and 0 for a page without parts.
	if len(parts) > 0 {
		result.NextPartNumberMarker = parts[len(parts)-1].PartNumber
	}

	writeXMLResponse(w, result)
}

// requireBucket reports whether the bucket exists, and writes the error response
// where it does not.
func (s *Service) requireBucket(w http.ResponseWriter, r *http.Request, bucket string) bool {
	exists, err := s.storage.BucketExists(r.Context(), bucket)
	if err != nil {
		writeS3Error(w, r, "InternalError", "Internal server error", http.StatusInternalServerError)

		return false
	}

	if !exists {
		writeS3Error(w, r, errCodeNoSuchBucket, msgBucketNotExist, http.StatusNotFound)

		return false
	}

	return true
}

// GetBucketNotificationConfiguration handles GET /{bucket}?notification.
func (s *Service) GetBucketNotificationConfiguration(w http.ResponseWriter, r *http.Request) {
	bucket := r.PathValue("bucket")
	if !s.requireBucket(w, r, bucket) {
		return
	}

	resp := NotificationConfiguration{Xmlns: s3Namespace}
	if s.storage.IsEventBridgeEnabled(r.Context(), bucket) {
		resp.EventBridgeConfig = &EventBridgeConfig{}
	}

	resp.QueueConfigurations = s.storage.GetQueueConfigurations(r.Context(), bucket)
	resp.LambdaFunctionConfigurations = s.storage.GetLambdaConfigurations(r.Context(), bucket)
	resp.TopicConfigurations = s.storage.GetTopicConfigurations(r.Context(), bucket)

	writeXMLResponse(w, resp)
}

// PutBucketNotificationConfiguration handles PUT /{bucket}?notification.
func (s *Service) PutBucketNotificationConfiguration(w http.ResponseWriter, r *http.Request) {
	bucket := r.PathValue("bucket")
	if !s.requireBucket(w, r, bucket) {
		return
	}

	var config NotificationConfiguration
	if err := xml.NewDecoder(r.Body).Decode(&config); err != nil {
		writeS3Error(w, r, errCodeMalformedXML, "The XML you provided was not well-formed", http.StatusBadRequest)

		return
	}

	if err := validateNotificationConfiguration(&config); err != nil {
		writeS3Error(w, r, "InvalidArgument", err.Error(), http.StatusBadRequest)

		return
	}

	enabled := config.EventBridgeConfig != nil
	s.storage.SetEventBridgeNotification(r.Context(), bucket, enabled)
	s.storage.SetQueueConfigurations(r.Context(), bucket, config.QueueConfigurations)
	s.storage.SetLambdaConfigurations(r.Context(), bucket, config.LambdaFunctionConfigurations)
	s.storage.SetTopicConfigurations(r.Context(), bucket, config.TopicConfigurations)

	w.WriteHeader(http.StatusOK)
}

// PutBucketCors handles PUT /{bucket}?cors.
func (s *Service) PutBucketCors(w http.ResponseWriter, r *http.Request) {
	bucket := r.PathValue("bucket")
	if !s.requireBucket(w, r, bucket) {
		return
	}

	var config CORSConfiguration
	// A configuration holds at least one rule, and a rule a method and an origin.
	incomplete := func(rule CORSRule) bool { return len(rule.AllowedMethods) == 0 || len(rule.AllowedOrigins) == 0 }
	if err := xml.NewDecoder(r.Body).Decode(&config); err != nil || len(config.CORSRules) == 0 || slices.ContainsFunc(config.CORSRules, incomplete) {
		writeS3Error(w, r, errCodeMalformedXML, "The XML you provided was not well-formed", http.StatusBadRequest)

		return
	}

	s.storage.SetCORSConfiguration(r.Context(), bucket, config.CORSRules)

	w.WriteHeader(http.StatusOK)
}

// GetBucketCors handles GET /{bucket}?cors. Returns the CORS configuration
// previously set by PutBucketCors, or NoSuchCORSConfiguration if none.
func (s *Service) GetBucketCors(w http.ResponseWriter, r *http.Request) {
	bucket := r.PathValue("bucket")
	if !s.requireBucket(w, r, bucket) {
		return
	}

	rules := s.storage.GetCORSRules(r.Context(), bucket)

	if len(rules) == 0 {
		writeS3Error(w, r, "NoSuchCORSConfiguration", "The CORS configuration does not exist", http.StatusNotFound)

		return
	}

	writeXMLResponse(w, CORSConfiguration{CORSRules: rules})
}

// DeleteBucketCors handles DELETE /{bucket}?cors.
func (s *Service) DeleteBucketCors(w http.ResponseWriter, r *http.Request) {
	bucket := r.PathValue("bucket")

	if err := s.storage.DeleteBucketCORS(r.Context(), bucket); err != nil {
		writeBucketErrorOrInternal(w, r, err)

		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// handleMultipartError handles errors from multipart upload operations.
func handleMultipartError(w http.ResponseWriter, r *http.Request, err error) {
	var bucketErr *BucketError
	if errors.As(err, &bucketErr) {
		writeS3Error(w, r, bucketErr.Code, bucketErr.Message, http.StatusNotFound)

		return
	}

	var objectErr *ObjectError
	if errors.As(err, &objectErr) {
		// NoSuchKey (existing callers) is 404; PreconditionFailed
		// (CompleteMultipartUploadIf, see checkPutCondition) is 412.
		writeS3Error(w, r, objectErr.Code, objectErr.Message, objectErrorStatus(objectErr.Code))

		return
	}

	var multipartErr *MultipartError
	if errors.As(err, &multipartErr) {
		status := http.StatusNotFound

		switch multipartErr.Code {
		case errCodeInvalidPart, "InvalidPartOrder", "InvalidArgument", errCodeMalformedXML, errCodeEntityTooSmall:
			status = http.StatusBadRequest
		}

		writeS3Error(w, r, multipartErr.Code, multipartErr.Message, status)

		return
	}

	writeS3Error(w, r, "InternalError", "Internal server error", http.StatusInternalServerError)
}

// tagMap converts a decoded TagSet into a tag map, returning errDuplicateTagKey
// when a key repeats.
func tagMap(tagList []Tag) (map[string]string, error) {
	tags := make(map[string]string, len(tagList))

	for _, tag := range tagList {
		if _, duplicate := tags[tag.Key]; duplicate {
			return nil, errDuplicateTagKey
		}

		tags[tag.Key] = tag.Value
	}

	return tags, nil
}

// PutBucketTagging handles PUT /{bucket}?tagging.
func (s *Service) PutBucketTagging(w http.ResponseWriter, r *http.Request) {
	bucket := r.PathValue("bucket")

	body, err := io.ReadAll(r.Body)
	if err != nil {
		writeS3Error(w, r, "InternalError", "Failed to read request body", http.StatusInternalServerError)

		return
	}

	var tagging Tagging
	if err := xml.Unmarshal(body, &tagging); err != nil {
		writeS3Error(w, r, errCodeMalformedXML, "Invalid XML in request body", http.StatusBadRequest)

		return
	}

	tags, err := tagMap(tagging.TagSet.Tags)
	if err != nil {
		writeS3Error(w, r, errCodeInvalidTag, msgDuplicateTagKey, http.StatusBadRequest)

		return
	}

	if err := s.storage.PutBucketTagging(r.Context(), bucket, tags); err != nil {
		writeBucketErrorOrInternal(w, r, err)

		return
	}

	w.WriteHeader(http.StatusOK)
}

// GetBucketTagging handles GET /{bucket}?tagging. Real S3 answers NoSuchTagSet
// (404) for a bucket whose tag set is empty, not an empty Tagging document.
func (s *Service) GetBucketTagging(w http.ResponseWriter, r *http.Request) {
	bucket := r.PathValue("bucket")

	tags, err := s.storage.GetBucketTagging(r.Context(), bucket)
	if err != nil {
		writeBucketErrorOrInternal(w, r, err)

		return
	}

	if len(tags) == 0 {
		writeS3Error(w, r, "NoSuchTagSet", "The TagSet does not exist", http.StatusNotFound)

		return
	}

	tagging := Tagging{TagSet: TagSet{Tags: make([]Tag, 0, len(tags))}}

	keys := make([]string, 0, len(tags))
	for k := range tags {
		keys = append(keys, k)
	}

	sort.Strings(keys)

	for _, k := range keys {
		tagging.TagSet.Tags = append(tagging.TagSet.Tags, Tag{Key: k, Value: tags[k]})
	}

	writeXMLResponse(w, tagging)
}

// DeleteBucketTagging handles DELETE /{bucket}?tagging.
func (s *Service) DeleteBucketTagging(w http.ResponseWriter, r *http.Request) {
	bucket := r.PathValue("bucket")

	if err := s.storage.DeleteBucketTagging(r.Context(), bucket); err != nil {
		writeBucketErrorOrInternal(w, r, err)

		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// PutObjectTagging handles PUT /{bucket}/{key}?tagging.
func (s *Service) PutObjectTagging(w http.ResponseWriter, r *http.Request) {
	bucket := r.PathValue("bucket")
	key := r.PathValue("key")

	body, err := io.ReadAll(r.Body)
	if err != nil {
		writeS3Error(w, r, "InternalError", "Failed to read request body", http.StatusInternalServerError)

		return
	}

	var tagging Tagging
	if err := xml.Unmarshal(body, &tagging); err != nil {
		writeS3Error(w, r, errCodeMalformedXML, "Invalid XML in request body", http.StatusBadRequest)

		return
	}

	tags, err := objectTagMap(tagging.TagSet.Tags)
	if err != nil {
		writeTagError(w, r, err)

		return
	}

	versionID := r.URL.Query().Get("versionId")
	if err := s.storage.PutObjectTagging(r.Context(), bucket, key, versionID, tags); err != nil {
		handleGetObjectError(w, r, err)

		return
	}

	setRequestedVersionID(w, versionID)
	w.WriteHeader(http.StatusOK)
}

// setRequestedVersionID names the version a request addressed in its response.
func setRequestedVersionID(w http.ResponseWriter, versionID string) {
	if versionID != "" {
		w.Header().Set("x-amz-version-id", versionID)
	}
}

// DeleteObjectTagging handles DELETE /{bucket}/{key}?tagging. It removes the tag
// set only; the object itself is untouched.
func (s *Service) DeleteObjectTagging(w http.ResponseWriter, r *http.Request) {
	bucket := r.PathValue("bucket")
	key := r.PathValue("key")

	versionID := r.URL.Query().Get("versionId")
	if err := s.storage.DeleteObjectTagging(r.Context(), bucket, key, versionID); err != nil {
		handleGetObjectError(w, r, err)

		return
	}

	setRequestedVersionID(w, versionID)
	w.WriteHeader(http.StatusNoContent)
}

// GetObjectTagging handles GET /{bucket}/{key}?tagging.
func (s *Service) GetObjectTagging(w http.ResponseWriter, r *http.Request) {
	bucket := r.PathValue("bucket")
	key := r.PathValue("key")

	versionID := r.URL.Query().Get("versionId")

	tags, err := s.storage.GetObjectTagging(r.Context(), bucket, key, versionID)
	if err != nil {
		handleGetObjectError(w, r, err)

		return
	}

	setRequestedVersionID(w, versionID)

	tagging := Tagging{TagSet: TagSet{Tags: make([]Tag, 0, len(tags))}}

	keys := make([]string, 0, len(tags))
	for k := range tags {
		keys = append(keys, k)
	}

	sort.Strings(keys)

	for _, k := range keys {
		tagging.TagSet.Tags = append(tagging.TagSet.Tags, Tag{Key: k, Value: tags[k]})
	}

	w.Header().Set("Content-Type", "application/xml")

	resp, _ := xml.Marshal(tagging)
	_, _ = w.Write(resp)
}
