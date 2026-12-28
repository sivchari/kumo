package s3

import (
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	// maxPostFormMemory bounds in-memory buffering when parsing the multipart
	// form; larger uploads spill to temporary files.
	maxPostFormMemory = 32 << 20 // 32 MiB

	// maxPostObjectBodyBytes bounds the total POST body read from the wire,
	// mirroring AWS's own ceiling for a single PutObject/POST upload so a
	// client can't force unbounded disk/memory use before ParseMultipartForm
	// even gets a chance to spill to temp files.
	maxPostObjectBodyBytes = 5 << 30 // 5 GiB

	// maxTaggingXMLBytes bounds the "tagging" form field before it is decoded.
	// The largest tag set S3 allows, with every character escaped, stays under
	// it; it exists to stop a client from forcing unbounded XML decoding work.
	maxTaggingXMLBytes = 32 << 10 // 32 KiB

	postFileField      = "file"
	postKeyField       = "key"
	postPolicyField    = "policy"
	postFilenameVar    = "${filename}"
	postRedirectField  = "success_action_redirect"
	postLegacyRedirect = "redirect"
	postStatusField    = "success_action_status"
	postStatusOK       = "200"
	postStatusCreated  = "201"
	postMetadataPrefix = "x-amz-meta-"
)

// PostObject handles POST /{bucket} with a multipart/form-data body, the
// browser-based ("presigned POST") upload form. The signed policy is supplied
// as form fields rather than as an Authorization header or query string.
// See https://docs.aws.amazon.com/AmazonS3/latest/API/RESTObjectPOST.html
func (s *Service) PostObject(w http.ResponseWriter, r *http.Request) {
	bucket := r.PathValue("bucket")
	if bucket == "" {
		writeS3Error(w, r, "InvalidBucketName", "The specified bucket is not valid.", http.StatusBadRequest)

		return
	}

	s.applyCORSHeaders(w, r, bucket)

	upload, ok := parsePostUpload(w, r, bucket)

	if r.MultipartForm != nil {
		defer func() { _ = r.MultipartForm.RemoveAll() }()
	}

	if !ok {
		return
	}

	defer func() { _ = upload.file.Close() }()

	tags, ok := parsePostTagging(w, r)
	if !ok {
		return
	}

	obj, err := s.storage.PutObject(r.Context(), bucket, upload.key, upload.file, upload.metadata)
	if err != nil {
		var bucketErr *BucketError
		if errors.As(err, &bucketErr) {
			writeS3Error(w, r, bucketErr.Code, bucketErr.Message, http.StatusNotFound)

			return
		}

		writeS3Error(w, r, "InternalError", "Internal server error", http.StatusInternalServerError)

		return
	}

	if len(tags) > 0 {
		_ = s.storage.PutObjectTagging(r.Context(), bucket, upload.key, obj.VersionID, tags)
	}

	w.Header().Set("ETag", obj.ETag)

	if obj.VersionID != "" {
		w.Header().Set("x-amz-version-id", obj.VersionID)
	}

	s.notifyObjectCreated(bucket, upload.key, "s3:ObjectCreated:Post", obj,
		s.emitSQSNotifications, s.emitLambdaNotifications)

	writePostObjectResponse(w, r, bucket, upload.key, obj)
}

// postUpload holds the data extracted from a POST Object multipart form. The
// caller owns closing file once it is done reading the object content.
type postUpload struct {
	key      string
	file     multipart.File
	metadata map[string]string
}

// parsePostUpload parses the multipart form, validates the policy, resolves the
// object key, and opens the uploaded file. On failure it writes an error
// response and returns ok=false. The caller is responsible for closing
// upload.file and for cleaning up r.MultipartForm.
func parsePostUpload(w http.ResponseWriter, r *http.Request, bucket string) (postUpload, bool) {
	r.Body = http.MaxBytesReader(w, r.Body, maxPostObjectBodyBytes)

	if err := r.ParseMultipartForm(maxPostFormMemory); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeS3Error(w, r, "EntityTooLarge", "Your proposed upload exceeds the maximum allowed size.", http.StatusBadRequest)

			return postUpload{}, false
		}

		writeS3Error(w, r, "MalformedPOSTRequest", "The body of your POST request is not well-formed multipart/form-data.", http.StatusBadRequest)

		return postUpload{}, false
	}

	files := r.MultipartForm.File[postFileField]
	if len(files) == 0 {
		writeS3Error(w, r, "InvalidArgument", "POST requires exactly one file upload per request.", http.StatusBadRequest)

		return postUpload{}, false
	}

	fileHeader := files[0]

	key := r.FormValue(postKeyField)
	if key == "" {
		writeS3Error(w, r, "InvalidArgument", "Bucket POST must contain a field named 'key'. If it is specified, please check the order of the fields.", http.StatusBadRequest)

		return postUpload{}, false
	}

	// ${filename} is replaced with the uploaded file's original name.
	key = strings.ReplaceAll(key, postFilenameVar, fileHeader.Filename)

	if policy := r.FormValue(postPolicyField); policy != "" {
		if err := checkPostPolicy(policy, bucket, key, r.MultipartForm.Value, fileHeader.Size); err != nil {
			writePostPolicyError(w, r, err)

			return postUpload{}, false
		}
	}

	metadata, err := postObjectMetadata(r, fileHeader)
	if err != nil {
		handlePutObjectError(w, r, err)

		return postUpload{}, false
	}

	file, err := fileHeader.Open()
	if err != nil {
		writeS3Error(w, r, "InternalError", "Internal server error", http.StatusInternalServerError)

		return postUpload{}, false
	}

	return postUpload{key: key, file: file, metadata: metadata}, true
}

// writePostPolicyError maps a policy validation error to an S3 error response.
func writePostPolicyError(w http.ResponseWriter, r *http.Request, err error) {
	var policyErr *postPolicyError
	if errors.As(err, &policyErr) {
		writeS3ErrorResponse(w, policyErr.Status, &ErrorResponse{
			Code:           policyErr.Code,
			Message:        policyErr.Message,
			ProposedSize:   policyErr.ProposedSize,
			MinSizeAllowed: policyErr.MinSizeAllowed,
			MaxSizeAllowed: policyErr.MaxSizeAllowed,
		})

		return
	}

	writeS3Error(w, r, "InternalError", "Internal server error", http.StatusInternalServerError)
}

// parsePolicyExpiration parses the policy expiration timestamp, accepting both
// the RFC3339 form the AWS SDK emits and the millisecond ISO8601 variant.
func parsePolicyExpiration(value string) (time.Time, error) {
	for _, layout := range []string{time.RFC3339, "2006-01-02T15:04:05.000Z", "2006-01-02T15:04:05Z"} {
		if t, err := time.Parse(layout, value); err == nil {
			return t, nil
		}
	}

	return time.Time{}, fmt.Errorf("unrecognized expiration format: %q", value)
}

// postObjectMetadata extracts the object metadata carried by the form fields:
// an explicit Content-Type field (falling back to the file part's own type),
// the other system-defined metadata and any x-amz-meta-* user metadata.
//
// Field names are matched without regard to case.
func postObjectMetadata(r *http.Request, fileHeader *multipart.FileHeader) (map[string]string, error) {
	fields := make(http.Header)

	for name, values := range r.MultipartForm.Value {
		if len(values) > 0 {
			fields.Set(name, values[0])
		}
	}

	system, err := systemMetadataFromHeader(fields)
	if err != nil {
		return nil, err
	}

	metadata := make(map[string]string)
	system.addTo(metadata)

	if ct := fields.Get(contentTypeHeader); ct != "" {
		metadata[contentTypeHeader] = ct
	} else if ct := fileHeader.Header.Get(contentTypeHeader); ct != "" {
		metadata[contentTypeHeader] = ct
	}

	for name, values := range r.MultipartForm.Value {
		if len(values) == 0 {
			continue
		}

		if metaKey, found := strings.CutPrefix(strings.ToLower(name), postMetadataPrefix); found {
			metadata[metaKey] = values[0]
		}
	}

	return metadata, nil
}

// parsePostTagging returns the tags of the optional "tagging" form field, an XML
// <Tagging> document. On a tag set S3 refuses it writes the error response and
// returns ok=false.
func parsePostTagging(w http.ResponseWriter, r *http.Request) (map[string]string, bool) {
	raw := r.FormValue("tagging")
	if raw == "" {
		return nil, true
	}

	var doc Tagging

	// A document past the limit is cut off and does not decode.
	decoder := xml.NewDecoder(io.LimitReader(strings.NewReader(raw), maxTaggingXMLBytes))
	if decoder.Decode(&doc) != nil {
		writeS3Error(w, r, errCodeMalformedXML, "Invalid XML in request body", http.StatusBadRequest)

		return nil, false
	}

	tags, err := objectTagMap(doc.TagSet.Tags)
	if err != nil {
		writeTagError(w, r, err)

		return nil, false
	}

	return tags, true
}

// writePostObjectResponse writes the POST Object response according to the
// success_action_redirect / success_action_status fields, defaulting to 204.
func writePostObjectResponse(w http.ResponseWriter, r *http.Request, bucket, key string, obj *Object) {
	location := fmt.Sprintf("http://%s/%s/%s", r.Host, bucket, key)

	redirect := r.FormValue(postRedirectField)
	if redirect == "" {
		redirect = r.FormValue(postLegacyRedirect)
	}

	if redirect != "" {
		if u, err := url.Parse(redirect); err == nil {
			q := u.Query()
			q.Set("bucket", bucket)
			q.Set("key", key)
			q.Set("etag", obj.ETag)
			u.RawQuery = q.Encode()

			w.Header().Set("Location", u.String())
			w.WriteHeader(http.StatusSeeOther)

			return
		}
	}

	switch r.FormValue(postStatusField) {
	case postStatusOK:
		w.WriteHeader(http.StatusOK)
	case postStatusCreated:
		w.Header().Set(contentTypeHeader, "application/xml")
		w.WriteHeader(http.StatusCreated)

		_, _ = io.WriteString(w, xmlHeader)
		_ = xml.NewEncoder(w).Encode(PostResponse{
			Location: location,
			Bucket:   bucket,
			Key:      key,
			ETag:     obj.ETag,
		})
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}
