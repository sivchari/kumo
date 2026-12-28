package s3

import (
	"context"
	"io"
	"net/http"
)

// PutBucketACL handles PUT /{bucket}?acl.
//
// It shares request parsing with PutObjectACL (see decodeObjectACL): the grant
// list comes from the AccessControlPolicy body or the `x-amz-acl` canned header,
// and the body wins when both arrive. kumo does not enforce the ACL.
func (s *Service) PutBucketACL(w http.ResponseWriter, r *http.Request) {
	bucket := r.PathValue("bucket")

	body, err := io.ReadAll(r.Body)
	if err != nil {
		writeS3Error(w, r, "InvalidRequest", "Failed to read body", http.StatusBadRequest)

		return
	}

	acl, err := decodeObjectACL(body, r.Header.Get("X-Amz-Acl"))
	if err != nil {
		writeS3Error(w, r, "MalformedACLError", err.Error(), http.StatusBadRequest)

		return
	}

	if err := s.storage.PutBucketACL(r.Context(), bucket, acl); err != nil {
		handleObjectACLError(w, r, err)

		return
	}

	w.WriteHeader(http.StatusOK)
}

// GetBucketACL handles GET /{bucket}?acl.
func (s *Service) GetBucketACL(w http.ResponseWriter, r *http.Request) {
	bucket := r.PathValue("bucket")

	acl, err := s.storage.GetBucketACL(r.Context(), bucket)
	if err != nil {
		handleObjectACLError(w, r, err)

		return
	}

	writeXMLResponse(w, encodeObjectACL(acl))
}

// PutBucketACL stores the ACL on the bucket.
func (s *MemoryStorage) PutBucketACL(_ context.Context, bucket string, acl *ObjectACL) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	b, ok := s.Buckets[bucket]
	if !ok {
		return &BucketError{Code: errCodeNoSuchBucket, Message: msgBucketNotExist, BucketName: bucket}
	}

	b.BucketACL = acl

	s.saveLocked()

	return nil
}

// GetBucketACL returns the stored bucket ACL, or the default owner-FULL_CONTROL
// ACL when none was set.
func (s *MemoryStorage) GetBucketACL(_ context.Context, bucket string) (*ObjectACL, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	b, ok := s.Buckets[bucket]
	if !ok {
		return nil, &BucketError{Code: errCodeNoSuchBucket, Message: msgBucketNotExist, BucketName: bucket}
	}

	if b.BucketACL != nil {
		return b.BucketACL.clone(), nil
	}

	return defaultACL(), nil
}
