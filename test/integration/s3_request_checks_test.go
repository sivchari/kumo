//go:build integration

package integration

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	awshttp "github.com/aws/aws-sdk-go-v2/aws/transport/http"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
)

// putRequestObject stores body at key and returns its ETag.
func putRequestObject(t *testing.T, client *s3.Client, bucket, key, body string) *string {
	t.Helper()

	out, err := client.PutObject(t.Context(), &s3.PutObjectInput{
		Bucket: aws.String(bucket), Key: aws.String(key), Body: strings.NewReader(body),
	})
	if err != nil {
		t.Fatal(err)
	}

	return out.ETag
}

// An upload whose data does not have the digest sent with it is not stored.
func TestS3_Upload_RefusesAWrongDigest(t *testing.T) {
	bucket := "test-wrong-digest"
	client := newRequestBucket(t, bucket)

	// The digests of no data, which "body" does not have.
	for name, tc := range map[string]struct {
		input s3.PutObjectInput
		code  string
	}{
		"md5":        {s3.PutObjectInput{ContentMD5: aws.String("1B2M2Y8AsgTpgAmY7PhCfg==")}, "BadDigest"},
		"bad md5":    {s3.PutObjectInput{ContentMD5: aws.String("not-a-digest")}, "InvalidDigest"},
		"crc32":      {s3.PutObjectInput{ChecksumCRC32: aws.String("AAAAAA==")}, "BadDigest"},
		"crc32c":     {s3.PutObjectInput{ChecksumCRC32C: aws.String("AAAAAA==")}, "BadDigest"},
		"crc64nvme":  {s3.PutObjectInput{ChecksumCRC64NVME: aws.String("AAAAAAAAAAA=")}, "BadDigest"},
		"sha1":       {s3.PutObjectInput{ChecksumSHA1: aws.String("2jmj7l5rSw0yVb/vlWAYkK/YBwk=")}, "BadDigest"},
		"sha256":     {s3.PutObjectInput{ChecksumSHA256: aws.String("47DEQpj8HBSa+/TImW+5JCeuQeRkm5NMpJWZG3hSuFU=")}, "BadDigest"},
		"bad sha256": {s3.PutObjectInput{ChecksumSHA256: aws.String("AAAA")}, "InvalidRequest"},
	} {
		t.Run(name, func(t *testing.T) {
			tc.input.Bucket, tc.input.Key = aws.String(bucket), aws.String(name)
			tc.input.Body = strings.NewReader("body")
			_, err := client.PutObject(t.Context(), &tc.input)
			assertS3Error(t, err, tc.code, http.StatusBadRequest)
			assertObjectAbsent(t, client, bucket, name)
		})
	}

	created, err := client.CreateMultipartUpload(t.Context(), &s3.CreateMultipartUploadInput{Bucket: aws.String(bucket), Key: aws.String("part")})
	if err != nil {
		t.Fatal(err)
	}

	_, err = client.UploadPart(t.Context(), &s3.UploadPartInput{
		Bucket: aws.String(bucket), Key: aws.String("part"), UploadId: created.UploadId, PartNumber: aws.Int32(1),
		Body: strings.NewReader("body"), ContentMD5: aws.String("1B2M2Y8AsgTpgAmY7PhCfg=="),
	})
	assertS3Error(t, err, "BadDigest", http.StatusBadRequest)

	// The digest an SDK computes is accepted for every algorithm kumo checks.
	for _, algorithm := range []types.ChecksumAlgorithm{
		types.ChecksumAlgorithmCrc32, types.ChecksumAlgorithmCrc32c, types.ChecksumAlgorithmCrc64nvme,
		types.ChecksumAlgorithmSha1, types.ChecksumAlgorithmSha256,
	} {
		if _, err := client.PutObject(t.Context(), &s3.PutObjectInput{
			Bucket: aws.String(bucket), Key: aws.String("right"), Body: strings.NewReader("body"), ChecksumAlgorithm: algorithm,
		}); err != nil {
			t.Errorf("%s: %v", algorithm, err)
		}
	}
}

// The checksum of a streamed upload arrives after its data, and is checked.
func TestS3_Upload_ChecksTheTrailingChecksum(t *testing.T) {
	bucket := "test-trailing-checksum"
	newRequestBucket(t, bucket)

	for _, tc := range []struct {
		key, trailer string
		status       int
	}{
		{"right", "x-amz-checksum-crc32:NhCmhg==\r\n", http.StatusOK},
		{"wrong", "x-amz-checksum-crc32:AAAAAA==\r\n", http.StatusBadRequest},
		{"missing", "", http.StatusBadRequest},
	} {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPut, testEndpoint()+"/"+bucket+"/"+tc.key,
			strings.NewReader("5\r\nhello\r\n0\r\n"+tc.trailer+"\r\n"))
		if err != nil {
			t.Fatal(err)
		}

		req.Header.Set("Content-Encoding", "aws-chunked")
		req.Header.Set("X-Amz-Content-Sha256", "STREAMING-UNSIGNED-PAYLOAD-TRAILER")
		req.Header.Set("X-Amz-Trailer", "x-amz-checksum-crc32")
		req.Header.Set("X-Amz-Decoded-Content-Length", "5")

		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}

		_ = resp.Body.Close()

		if resp.StatusCode != tc.status {
			t.Errorf("%s checksum: status = %d, want %d", tc.key, resp.StatusCode, tc.status)
		}
	}
}

// Every part of an upload but the last holds at least 5 MiB.
func TestS3_CompleteMultipartUpload_RefusesASmallPart(t *testing.T) {
	bucket := "test-small-part"
	client := newRequestBucket(t, bucket)

	created, err := client.CreateMultipartUpload(t.Context(), &s3.CreateMultipartUploadInput{Bucket: aws.String(bucket), Key: aws.String("key")})
	if err != nil {
		t.Fatal(err)
	}

	part := func(number int32, body io.Reader) types.CompletedPart {
		t.Helper()

		out, err := client.UploadPart(t.Context(), &s3.UploadPartInput{
			Bucket: aws.String(bucket), Key: aws.String("key"), UploadId: created.UploadId, PartNumber: &number, Body: body,
		})
		if err != nil {
			t.Fatal(err)
		}

		return types.CompletedPart{ETag: out.ETag, PartNumber: &number}
	}

	complete := func(parts ...types.CompletedPart) error {
		_, err := client.CompleteMultipartUpload(t.Context(), &s3.CompleteMultipartUploadInput{
			Bucket: aws.String(bucket), Key: aws.String("key"), UploadId: created.UploadId,
			MultipartUpload: &types.CompletedMultipartUpload{Parts: parts},
		})

		return err
	}

	first, last := part(1, strings.NewReader("small")), part(2, strings.NewReader("last"))
	assertS3Error(t, complete(first, last), "EntityTooSmall", http.StatusBadRequest)

	// The upload is kept, so that the part can be sent again.
	first = part(1, bytes.NewReader(make([]byte, 5<<20)))
	if err := complete(first, last); err != nil {
		t.Errorf("complete with a part of 5 MiB: %v", err)
	}
}

// An object is only copied onto itself if the copy changes it.
func TestS3_CopyObject_OntoItself(t *testing.T) {
	bucket := "test-self-copy"
	client := newRequestBucket(t, bucket)
	putRequestObject(t, client, bucket, "key", "body")

	input := &s3.CopyObjectInput{Bucket: aws.String(bucket), Key: aws.String("key"), CopySource: aws.String(bucket + "/key")}
	_, err := client.CopyObject(t.Context(), input)
	assertS3Error(t, err, "InvalidRequest", http.StatusBadRequest)

	input.MetadataDirective = types.MetadataDirectiveReplace
	if _, err := client.CopyObject(t.Context(), input); err != nil {
		t.Errorf("copy that replaces the metadata: %v", err)
	}
}

// UploadPartCopy holds the source to the conditions CopyObject does. A matching
// ETag passes a source that was modified since.
func TestS3_UploadPartCopy_SourceConditions(t *testing.T) {
	bucket := "test-copy-conditions"
	client := newRequestBucket(t, bucket)
	etag := putRequestObject(t, client, bucket, "key", "body")

	created, err := client.CreateMultipartUpload(t.Context(), &s3.CreateMultipartUploadInput{Bucket: aws.String(bucket), Key: aws.String("copy")})
	if err != nil {
		t.Fatal(err)
	}

	input := &s3.UploadPartCopyInput{
		Bucket: aws.String(bucket), Key: aws.String("copy"), UploadId: created.UploadId, PartNumber: aws.Int32(1),
		CopySource: aws.String(bucket + "/key"), CopySourceIfMatch: aws.String(`"other"`),
	}
	_, err = client.UploadPartCopy(t.Context(), input)
	assertS3Error(t, err, "PreconditionFailed", http.StatusPreconditionFailed)

	input.CopySourceIfMatch, input.CopySourceIfUnmodifiedSince = etag, aws.Time(time.Unix(0, 0))
	if _, err := client.UploadPartCopy(t.Context(), input); err != nil {
		t.Errorf("copy of a source that matches: %v", err)
	}
}

// A presigned URL cannot be valid for a negative time.
func TestS3_PresignedURL_NegativeExpiry(t *testing.T) {
	bucket := "test-negative-expiry"
	client := newRequestBucket(t, bucket)
	putRequestObject(t, client, bucket, "key", "body")

	status, code := sendS3(t, http.MethodGet, "/"+bucket+"/key?X-Amz-Date=20300101T000000Z&X-Amz-Expires=-5&X-Amz-Signature=sig", "")
	if status != http.StatusBadRequest || code != "AuthorizationQueryParametersError" {
		t.Errorf("GET = %d %q, want 400 AuthorizationQueryParametersError", status, code)
	}
}

// DeleteObjects takes 1,000 keys at most, and deletes none of more.
func TestS3_DeleteObjects_TooManyKeys(t *testing.T) {
	bucket := "test-too-many-keys"
	client := newRequestBucket(t, bucket)
	putRequestObject(t, client, bucket, "key-0", "body")

	objects := make([]types.ObjectIdentifier, 1001)
	for i := range objects {
		objects[i] = types.ObjectIdentifier{Key: aws.String(fmt.Sprintf("key-%d", i))}
	}

	_, err := client.DeleteObjects(t.Context(), &s3.DeleteObjectsInput{Bucket: aws.String(bucket), Delete: &types.Delete{Objects: objects}})
	assertS3Error(t, err, "MalformedXML", http.StatusBadRequest)

	if _, err := client.HeadObject(t.Context(), &s3.HeadObjectInput{Bucket: aws.String(bucket), Key: aws.String("key-0")}); err != nil {
		t.Errorf("the refused request deleted an object: %v", err)
	}
}

// A configuration that does not parse, or names a missing bucket, is not
// answered as stored.
func TestS3_BucketConfiguration_Refused(t *testing.T) {
	newRequestBucket(t, "test-refused-config")

	const (
		bucket  = "/test-refused-config"
		missing = "/test-refused-config-missing"
		rules   = "<CORSConfiguration><CORSRule><AllowedMethod>GET</AllowedMethod><AllowedOrigin>*</AllowedOrigin></CORSRule></CORSConfiguration>"
	)

	for _, tc := range []struct {
		method, target, body string
		status               int
		code                 string
	}{
		{http.MethodPut, bucket + "?notification", "<x", http.StatusBadRequest, "MalformedXML"},
		{http.MethodPut, missing + "?notification", "<NotificationConfiguration/>", http.StatusNotFound, "NoSuchBucket"},
		{http.MethodPut, bucket + "?cors", "<CORSConfiguration/>", http.StatusBadRequest, "MalformedXML"},
		{http.MethodPut, bucket + "?cors", "<CORSConfiguration><CORSRule><AllowedOrigin>*</AllowedOrigin></CORSRule></CORSConfiguration>", http.StatusBadRequest, "MalformedXML"},
		{http.MethodPut, bucket + "?cors", "<CORSConfiguration><CORSRule><AllowedMethod>GET</AllowedMethod></CORSRule></CORSConfiguration>", http.StatusBadRequest, "MalformedXML"},
		{http.MethodPut, missing + "?cors", rules, http.StatusNotFound, "NoSuchBucket"},
		{http.MethodGet, missing + "?cors", "", http.StatusNotFound, "NoSuchBucket"},
		{http.MethodPut, bucket + "?policy", "<x", http.StatusBadRequest, "MalformedPolicy"},
	} {
		if status, code := sendS3(t, tc.method, tc.target, tc.body); status != tc.status || code != tc.code {
			t.Errorf("%s %s %q = %d %q, want %d %q", tc.method, tc.target, tc.body, status, code, tc.status, tc.code)
		}
	}
}

// HeadObject answers its conditions and a range as GetObject does.
func TestS3_HeadObject_ConditionsAndRange(t *testing.T) {
	bucket := "test-head-conditions"
	client := newRequestBucket(t, bucket)
	etag := putRequestObject(t, client, bucket, "key", "0123456789")

	for name, tc := range map[string]struct {
		input  s3.HeadObjectInput
		status int
	}{
		"matches none-match": {s3.HeadObjectInput{IfNoneMatch: etag}, http.StatusNotModified},
		"fails match":        {s3.HeadObjectInput{IfMatch: aws.String(`"other"`)}, http.StatusPreconditionFailed},
		"range past the end": {s3.HeadObjectInput{Range: aws.String("bytes=10-")}, http.StatusRequestedRangeNotSatisfiable},
	} {
		tc.input.Bucket, tc.input.Key = aws.String(bucket), aws.String("key")
		_, err := client.HeadObject(t.Context(), &tc.input)

		var response *awshttp.ResponseError
		if !errors.As(err, &response) || response.HTTPStatusCode() != tc.status {
			t.Errorf("%s: err = %v, want status %d", name, err, tc.status)
		}
	}

	out, err := client.HeadObject(t.Context(), &s3.HeadObjectInput{
		Bucket: aws.String(bucket), Key: aws.String("key"), Range: aws.String("bytes=2-5"),
	})
	if err != nil {
		t.Fatal(err)
	}

	if aws.ToInt64(out.ContentLength) != 4 || aws.ToString(out.ContentRange) != "bytes 2-5/10" {
		t.Errorf("range = %d bytes, %q, want 4 and bytes 2-5/10", aws.ToInt64(out.ContentLength), aws.ToString(out.ContentRange))
	}
}

// newRequestBucket returns a client and a new bucket, which is emptied and
// removed with the test.
func newRequestBucket(t *testing.T, bucket string) *s3.Client {
	t.Helper()

	client := newS3Client(t)
	if _, err := client.CreateBucket(t.Context(), &s3.CreateBucketInput{Bucket: aws.String(bucket)}); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		out, _ := client.ListObjectsV2(context.Background(), &s3.ListObjectsV2Input{Bucket: aws.String(bucket)})
		if out != nil {
			for _, object := range out.Contents {
				_, _ = client.DeleteObject(context.Background(), &s3.DeleteObjectInput{Bucket: aws.String(bucket), Key: object.Key})
			}
		}

		_, _ = client.DeleteBucket(context.Background(), &s3.DeleteBucketInput{Bucket: aws.String(bucket)})
	})

	return client
}

// manyTags returns n tags as the value of x-amz-tagging and as a POST form's
// XML document.
func manyTags(n int) (header, document string) {
	var pairs []string

	var tags strings.Builder

	for i := range n {
		pairs = append(pairs, fmt.Sprintf("k%d=v", i))
		fmt.Fprintf(&tags, "<Tag><Key>k%d</Key><Value>v</Value></Tag>", i)
	}

	return strings.Join(pairs, "&"), "<Tagging><TagSet>" + tags.String() + "</TagSet></Tagging>"
}

// A tag set S3 refuses fails the upload, and no object is stored without it.
func TestS3_PutObject_RefusesATagSetBeforeStoring(t *testing.T) {
	bucket := "test-refused-tags"
	client := newRequestBucket(t, bucket)
	elevenTags, _ := manyTags(11)

	for name, refused := range map[string]struct{ tagging, code string }{
		"broken escape": {"a=%zz", "InvalidArgument"},
		"eleven tags":   {elevenTags, "BadRequest"},
		"long key":      {strings.Repeat("k", 129) + "=v", "InvalidTag"},
		"long value":    {"k=" + strings.Repeat("v", 257), "InvalidTag"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := client.PutObject(t.Context(), &s3.PutObjectInput{
				Bucket: aws.String(bucket), Key: aws.String(name), Body: strings.NewReader("body"), Tagging: aws.String(refused.tagging),
			})
			assertS3Error(t, err, refused.code, http.StatusBadRequest)
			assertObjectAbsent(t, client, bucket, name)
		})
	}
}

// The other writes that take tags hold them to the same limits.
func TestS3_Tagging_LimitsApplyToEveryWrite(t *testing.T) {
	bucket := "test-tag-limits"
	client := newRequestBucket(t, bucket)
	elevenTags, document := manyTags(11)

	if _, err := client.PutObject(t.Context(), &s3.PutObjectInput{
		Bucket: aws.String(bucket), Key: aws.String("source"), Body: strings.NewReader("body"),
	}); err != nil {
		t.Fatal(err)
	}

	t.Run("copy", func(t *testing.T) {
		_, err := client.CopyObject(t.Context(), &s3.CopyObjectInput{
			Bucket: aws.String(bucket), Key: aws.String("copy"), CopySource: aws.String(bucket + "/source"),
			TaggingDirective: types.TaggingDirectiveReplace, Tagging: aws.String(elevenTags),
		})
		assertS3Error(t, err, "BadRequest", http.StatusBadRequest)
		assertObjectAbsent(t, client, bucket, "copy")
	})

	t.Run("put tagging", func(t *testing.T) {
		var tags []types.Tag
		for i := range 11 {
			tags = append(tags, types.Tag{Key: aws.String(fmt.Sprintf("k%d", i)), Value: aws.String("v")})
		}

		_, err := client.PutObjectTagging(t.Context(), &s3.PutObjectTaggingInput{
			Bucket: aws.String(bucket), Key: aws.String("source"), Tagging: &types.Tagging{TagSet: tags},
		})
		assertS3Error(t, err, "BadRequest", http.StatusBadRequest)
	})

	for name, refused := range map[string]struct{ tagging, code, message string }{
		"posted tags":   {document, "BadRequest", "Object tags cannot be greater than 10"},
		"posted broken": {"<Tagging>", "MalformedXML", "Invalid XML in request body"},
	} {
		t.Run(name, func(t *testing.T) {
			fields := map[string]string{"tagging": refused.tagging}
			presigned := presignPost(t, bucket, "posted", map[string]string{"tagging": refused.tagging})

			resp := postPresignedForm(t, presigned, []byte("body"), fields)
			readS3Error(t, resp, http.StatusBadRequest, refused.code, refused.message)
			assertObjectAbsent(t, client, bucket, "posted")
		})
	}
}
