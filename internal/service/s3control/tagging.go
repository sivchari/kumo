package s3control

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"
)

// Limits and messages of the S3 Control generic tagging API.
const (
	maxTags        = 50
	maxTagKeyLen   = 128
	maxTagValueLen = 256

	invalidTagMessage = "This request contains a tag key or value that isn't valid. " +
		"Valid characters include the following: [a-zA-Z+-=._:/]. " +
		"Tag keys can contain up to 128 characters. Tag values can contain up to 256 characters."
	invalidURIMessage = "Couldn't parse the specified URI."

	// arnFields is the number of colon-separated fields of an ARN.
	arnFields = 6
)

// ErrBucketNotFound is returned by a BucketTagStore for a bucket that does not exist.
var ErrBucketNotFound = errors.New("s3control: bucket not found")

// BucketTagStore reads and writes the tag set of an S3 bucket.
//
// S3 Control tagging of a bucket ARN and the S3 bucket tagging API are two
// views of one tag set, so the store is backed by the S3 service rather than
// by S3 Control's own storage.
type BucketTagStore interface {
	// GetBucketTags returns the tags of bucket, or ErrBucketNotFound.
	GetBucketTags(ctx context.Context, bucket string) (map[string]string, error)
	// UpdateBucketTags atomically replaces the tags of bucket with the map
	// update returns for a private copy of the current tags. It returns
	// ErrBucketNotFound for a missing bucket and update's error unchanged
	// (wrapped) when update fails.
	UpdateBucketTags(ctx context.Context, bucket string, update func(current map[string]string) (map[string]string, error)) error
}

// SetBucketTagStore installs the store that serves tagging of bucket ARNs.
// Without one, every bucket is reported as missing.
func (s *Service) SetBucketTagStore(store BucketTagStore) {
	s.bucketTags = store
}

// tagKeyValuePattern is the character set the S3 Control model allows in tag
// keys and values.
var tagKeyValuePattern = regexp.MustCompile(`^[\p{L}\p{Z}\p{N}_.:/=+\-@]*$`)

// resourceKind classifies the resource an ARN addresses.
type resourceKind int

const (
	// resourceBucket is a general purpose bucket (arn:aws:s3:::name).
	resourceBucket resourceKind = iota
	// resourceUnsupported is a well-formed S3 ARN of a resource type whose tags kumo does not hold.
	resourceUnsupported
	// resourceInvalid is an ARN that does not address a taggable resource.
	resourceInvalid
)

// unsupportedResourcePrefixes are the resource types S3 Control tags that kumo
// has no tag storage for.
var unsupportedResourcePrefixes = []string{
	"accesspoint/", "job/", "storage-lens/", "storage-lens-group/", "access-grants/",
}

// parseResourceARN classifies arn and, for a bucket ARN, returns the bucket name.
func parseResourceARN(arn string) (resourceKind, string) {
	parts := strings.SplitN(arn, ":", arnFields)
	if len(parts) != arnFields || parts[0] != "arn" {
		return resourceInvalid, ""
	}

	service, region, account, resource := parts[2], parts[3], parts[4], parts[5]

	switch service {
	case "s3express":
		return resourceUnsupported, ""
	case "s3":
	default:
		return resourceInvalid, ""
	}

	if region == "" && account == "" {
		if resource == "" || strings.ContainsAny(resource, "/:") {
			return resourceInvalid, ""
		}

		return resourceBucket, resource
	}

	// Any other regional form, such as the bucket resource "bucket/name",
	// is not addressable by generic tagging; AWS answers InvalidURI for it.
	for _, prefix := range unsupportedResourcePrefixes {
		if strings.HasPrefix(resource, prefix) {
			return resourceUnsupported, ""
		}
	}

	return resourceInvalid, ""
}

// tagTarget validates the account header and ARN of a generic tagging
// request and returns the bucket it addresses. It writes the error response
// and returns false when the request cannot proceed.
func (s *Service) tagTarget(w http.ResponseWriter, r *http.Request) (string, bool) {
	if r.Header.Get(headerAccountID) == "" {
		writeError(w, ErrInvalidRequest, "Missing x-amz-account-id header", http.StatusBadRequest)

		return "", false
	}

	arn := r.PathValue("resourceArn")

	kind, bucket := parseResourceARN(arn)

	switch kind {
	case resourceBucket:
		return bucket, true
	case resourceUnsupported:
		writeError(w, ErrInvalidRequest, "Tagging is not supported for the resource type of "+arn, http.StatusBadRequest)
	case resourceInvalid:
		writeErrorResponse(w, &Error{Code: ErrInvalidURI, Message: invalidURIMessage, URI: "tags/" + arn}, http.StatusBadRequest)
	}

	return "", false
}

// ListTagsForResource handles the ListTagsForResource API.
func (s *Service) ListTagsForResource(w http.ResponseWriter, r *http.Request) {
	bucket, ok := s.tagTarget(w, r)
	if !ok {
		return
	}

	tags, err := s.getBucketTags(r.Context(), bucket)
	if err != nil {
		handleError(w, err)

		return
	}

	writeXMLResponse(w, &ListTagsForResourceResult{Tags: sortedTags(tags)})
}

// TagResource handles the TagResource API.
func (s *Service) TagResource(w http.ResponseWriter, r *http.Request) {
	bucket, ok := s.tagTarget(w, r)
	if !ok {
		return
	}

	var req TagResourceRequest
	if err := xml.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, "MalformedXML", "The XML you provided was not well-formed or did not validate against our published schema.", http.StatusBadRequest)

		return
	}

	if err := validateTags(req.Tags); err != nil {
		handleError(w, err)

		return
	}

	err := s.updateBucketTags(r.Context(), bucket, func(current map[string]string) (map[string]string, error) {
		for _, t := range req.Tags {
			current[t.Key] = t.Value
		}

		if len(current) > maxTags {
			return nil, &Error{Code: ErrBadRequest, Message: fmt.Sprintf("Bucket tag count cannot be greater than %d", maxTags)}
		}

		return current, nil
	})
	if err != nil {
		handleError(w, err)

		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// UntagResource handles the UntagResource API. Keys the resource does not
// carry are ignored.
func (s *Service) UntagResource(w http.ResponseWriter, r *http.Request) {
	bucket, ok := s.tagTarget(w, r)
	if !ok {
		return
	}

	keys := r.URL.Query()["tagKeys"]

	err := s.updateBucketTags(r.Context(), bucket, func(current map[string]string) (map[string]string, error) {
		for _, k := range keys {
			delete(current, k)
		}

		return current, nil
	})
	if err != nil {
		handleError(w, err)

		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// getBucketTags reads the tags of bucket from the installed store.
func (s *Service) getBucketTags(ctx context.Context, bucket string) (map[string]string, error) {
	if s.bucketTags == nil {
		return nil, noSuchBucket()
	}

	tags, err := s.bucketTags.GetBucketTags(ctx, bucket)
	if err != nil {
		return nil, mapBucketError(err)
	}

	return tags, nil
}

// updateBucketTags rewrites the tags of bucket through the installed store.
func (s *Service) updateBucketTags(ctx context.Context, bucket string, update func(map[string]string) (map[string]string, error)) error {
	if s.bucketTags == nil {
		return noSuchBucket()
	}

	if err := s.bucketTags.UpdateBucketTags(ctx, bucket, update); err != nil {
		return mapBucketError(err)
	}

	return nil
}

// mapBucketError converts a store error to the S3 Control error to return.
func mapBucketError(err error) error {
	if errors.Is(err, ErrBucketNotFound) {
		return noSuchBucket()
	}

	var apiErr *Error
	if errors.As(err, &apiErr) {
		return apiErr
	}

	return err
}

func noSuchBucket() *Error {
	return &Error{Code: ErrNoSuchBucket, Message: "The specified bucket does not exist"}
}

// validateTags rejects tags AWS refuses: out-of-range or malformed keys and
// values, and duplicate keys.
func validateTags(tags []Tag) error {
	seen := make(map[string]struct{}, len(tags))

	for _, t := range tags {
		keyLen, valueLen := utf8.RuneCountInString(t.Key), utf8.RuneCountInString(t.Value)

		if keyLen < 1 || keyLen > maxTagKeyLen || valueLen > maxTagValueLen ||
			!tagKeyValuePattern.MatchString(t.Key) || !tagKeyValuePattern.MatchString(t.Value) {
			return &Error{Code: ErrInvalidTag, Message: invalidTagMessage}
		}

		if _, dup := seen[t.Key]; dup {
			return &Error{Code: ErrInvalidTag, Message: "Cannot provide multiple Tags with the same key"}
		}

		seen[t.Key] = struct{}{}
	}

	if len(tags) > maxTags {
		return &Error{Code: ErrBadRequest, Message: fmt.Sprintf("Bucket tag count cannot be greater than %d", maxTags)}
	}

	return nil
}

// sortedTags returns tags ordered by key so responses are deterministic.
func sortedTags(tags map[string]string) []Tag {
	out := make([]Tag, 0, len(tags))
	for k, v := range tags {
		out = append(out, Tag{Key: k, Value: v})
	}

	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })

	return out
}
