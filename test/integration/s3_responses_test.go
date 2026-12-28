//go:build integration

package integration

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/xml"
	"hash/crc32"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
)

// A bucket name outside the naming rules is refused.
func TestS3_CreateBucket_Names(t *testing.T) {
	for _, name := range []string{
		"ab", strings.Repeat("a", 64), "Upper-case", "under_score", "-leading", "trailing.", "two..dots",
		"192.168.5.4", "xn--name", "sthree-name", "amzn-s3-demo-name", "name-s3alias", "name--ol-s3",
		"name.mrap", "name--x-s3", "name--table-s3",
	} {
		if status, code := sendS3(t, http.MethodPut, "/"+name, ""); status != http.StatusBadRequest || code != "InvalidBucketName" {
			t.Errorf("CreateBucket(%q) = %d %q, want 400 InvalidBucketName", name, status, code)
		}
	}

	client := newS3Client(t)

	for _, name := range []string{"a.b", "1-name.with.dots", strings.Repeat("b", 63)} {
		if _, err := client.CreateBucket(t.Context(), &s3.CreateBucketInput{Bucket: aws.String(name)}); err != nil {
			t.Errorf("CreateBucket(%q): %v", name, err)

			continue
		}

		t.Cleanup(func() {
			_, _ = client.DeleteBucket(context.Background(), &s3.DeleteBucketInput{Bucket: aws.String(name)})
		})
	}
}

// Creating an owned bucket again succeeds in us-east-1 and conflicts elsewhere,
// and each bucket reports the location it was created with.
func TestS3_CreateBucket_AgainAndLocation(t *testing.T) {
	client := newRequestBucket(t, "test-again-default")
	regional := &s3.CreateBucketInput{
		Bucket:                    aws.String("test-again-regional"),
		CreateBucketConfiguration: &types.CreateBucketConfiguration{LocationConstraint: types.BucketLocationConstraintEuWest1},
	}

	if _, err := client.CreateBucket(t.Context(), regional); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteBucket(context.Background(), &s3.DeleteBucketInput{Bucket: regional.Bucket})
	})

	if _, err := client.CreateBucket(t.Context(), &s3.CreateBucketInput{Bucket: aws.String("test-again-default")}); err != nil {
		t.Errorf("creating a us-east-1 bucket again: %v", err)
	}

	_, err := client.CreateBucket(t.Context(), regional)
	assertS3Error(t, err, "BucketAlreadyOwnedByYou", http.StatusConflict)

	for bucket, want := range map[string]types.BucketLocationConstraint{"test-again-default": "", "test-again-regional": "eu-west-1"} {
		out, err := client.GetBucketLocation(t.Context(), &s3.GetBucketLocationInput{Bucket: aws.String(bucket)})
		if err != nil || out.LocationConstraint != want {
			t.Errorf("GetBucketLocation(%s) = %+v, %v, want %q", bucket, out, err, want)
		}
	}

	_, err = client.GetBucketLocation(t.Context(), &s3.GetBucketLocationInput{Bucket: aws.String("test-again-missing")})
	assertS3Error(t, err, "NoSuchBucket", http.StatusNotFound)
}

// Listings repeat their delimiter and, asked for encoding-type=url, encode the
// key names in them.
func TestS3_Listing_EncodingType(t *testing.T) {
	client := newRequestBucket(t, "test-listing-encoding")
	bucket := aws.String("test-listing-encoding")

	for _, key := range []string{"a b+c(1).txt", "dir one/file"} {
		if _, err := client.PutObject(t.Context(), &s3.PutObjectInput{Bucket: bucket, Key: aws.String(key), Body: strings.NewReader("x")}); err != nil {
			t.Fatal(err)
		}
	}

	v2, err := client.ListObjectsV2(t.Context(), &s3.ListObjectsV2Input{Bucket: bucket, Delimiter: aws.String("/"), EncodingType: types.EncodingTypeUrl})
	if err != nil {
		t.Fatal(err)
	}

	if got := aws.ToString(v2.Delimiter); got != "/" || v2.EncodingType != types.EncodingTypeUrl {
		t.Errorf("ListObjectsV2 Delimiter = %q, EncodingType = %q", got, v2.EncodingType)
	}

	const wantKey, wantPrefix = "a+b%2Bc%281%29.txt", "dir+one/"

	if len(v2.Contents) != 1 || aws.ToString(v2.Contents[0].Key) != wantKey ||
		len(v2.CommonPrefixes) != 1 || aws.ToString(v2.CommonPrefixes[0].Prefix) != wantPrefix {
		t.Errorf("ListObjectsV2 = %+v %+v, want %q and %q", v2.Contents, v2.CommonPrefixes, wantKey, wantPrefix)
	}

	v1, err := client.ListObjects(t.Context(), &s3.ListObjectsInput{Bucket: bucket, EncodingType: types.EncodingTypeUrl})
	if err != nil || len(v1.Contents) != 2 || aws.ToString(v1.Contents[0].Key) != wantKey {
		t.Errorf("ListObjects = %+v, %v, want %q first", v1, err, wantKey)
	}

	versions, err := client.ListObjectVersions(t.Context(), &s3.ListObjectVersionsInput{Bucket: bucket, Delimiter: aws.String("/"), EncodingType: types.EncodingTypeUrl})
	if err != nil || aws.ToString(versions.Delimiter) != "/" || len(versions.Versions) != 1 || aws.ToString(versions.Versions[0].Key) != wantKey {
		t.Errorf("ListObjectVersions = %+v, %v", versions, err)
	}

	if _, err := client.CreateMultipartUpload(t.Context(), &s3.CreateMultipartUploadInput{Bucket: bucket, Key: aws.String("up load")}); err != nil {
		t.Fatal(err)
	}

	uploads, err := client.ListMultipartUploads(t.Context(), &s3.ListMultipartUploadsInput{Bucket: bucket, EncodingType: types.EncodingTypeUrl})
	if err != nil || len(uploads.Uploads) != 1 || aws.ToString(uploads.Uploads[0].Key) != "up+load" {
		t.Errorf("ListMultipartUploads = %+v, %v", uploads, err)
	}

	if status, code := sendS3(t, http.MethodGet, "/test-listing-encoding?list-type=2&encoding-type=base64", ""); status != http.StatusBadRequest || code != "InvalidArgument" {
		t.Errorf("encoding-type=base64 = %d %q, want 400 InvalidArgument", status, code)
	}

	for _, key := range []string{"a b+c(1).txt", "dir one/file"} {
		_, _ = client.DeleteObject(context.Background(), &s3.DeleteObjectInput{Bucket: bucket, Key: aws.String(key)})
	}
}

// The Location of a completed upload is the URL of the object.
func TestS3_CompleteMultipartUpload_Location(t *testing.T) {
	client := newRequestBucket(t, "test-complete-location")
	bucket, key := aws.String("test-complete-location"), aws.String("dir/a b")

	upload, err := client.CreateMultipartUpload(t.Context(), &s3.CreateMultipartUploadInput{Bucket: bucket, Key: key})
	if err != nil {
		t.Fatal(err)
	}

	part, err := client.UploadPart(t.Context(), &s3.UploadPartInput{
		Bucket: bucket, Key: key, UploadId: upload.UploadId, PartNumber: aws.Int32(1), Body: strings.NewReader("data"),
	})
	if err != nil {
		t.Fatal(err)
	}

	out, err := client.CompleteMultipartUpload(t.Context(), &s3.CompleteMultipartUploadInput{
		Bucket: bucket, Key: key, UploadId: upload.UploadId,
		MultipartUpload: &types.CompletedMultipartUpload{Parts: []types.CompletedPart{{PartNumber: aws.Int32(1), ETag: part.ETag}}},
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteObject(context.Background(), &s3.DeleteObjectInput{Bucket: bucket, Key: key})
	})

	want := testEndpoint() + "/test-complete-location/dir/a%20b"
	if got := aws.ToString(out.Location); got != want {
		t.Errorf("Location = %q, want %q", got, want)
	}
}

// DeleteObjects names a delete marker it wrote apart from the version it
// deleted, and refuses a missing bucket as a whole.
func TestS3_DeleteObjects_Results(t *testing.T) {
	client := newRequestBucket(t, "test-delete-results")
	bucket, key := aws.String("test-delete-results"), aws.String("key")

	_, err := client.PutBucketVersioning(t.Context(), &s3.PutBucketVersioningInput{
		Bucket: bucket, VersioningConfiguration: &types.VersioningConfiguration{Status: types.BucketVersioningStatusEnabled},
	})
	if err != nil {
		t.Fatal(err)
	}

	put, err := client.PutObject(t.Context(), &s3.PutObjectInput{Bucket: bucket, Key: key, Body: strings.NewReader("x")})
	if err != nil {
		t.Fatal(err)
	}

	deleteOne := func(version *string) types.DeletedObject {
		out, err := client.DeleteObjects(t.Context(), &s3.DeleteObjectsInput{
			Bucket: bucket, Delete: &types.Delete{Objects: []types.ObjectIdentifier{{Key: key, VersionId: version}}},
		})
		if err != nil || len(out.Deleted) != 1 {
			t.Fatalf("DeleteObjects = %+v, %v", out, err)
		}

		return out.Deleted[0]
	}

	marker := deleteOne(nil)
	if marker.VersionId != nil || !aws.ToBool(marker.DeleteMarker) || marker.DeleteMarkerVersionId == nil {
		t.Errorf("deleting the key: VersionId = %q, DeleteMarker = %v, DeleteMarkerVersionId = %q",
			aws.ToString(marker.VersionId), aws.ToBool(marker.DeleteMarker), aws.ToString(marker.DeleteMarkerVersionId))
	}

	removed := deleteOne(marker.DeleteMarkerVersionId)
	if aws.ToString(removed.VersionId) != aws.ToString(marker.DeleteMarkerVersionId) || !aws.ToBool(removed.DeleteMarker) {
		t.Errorf("deleting the marker: %q, %v", aws.ToString(removed.VersionId), aws.ToBool(removed.DeleteMarker))
	}

	version := deleteOne(put.VersionId)
	if aws.ToString(version.VersionId) != aws.ToString(put.VersionId) || version.DeleteMarker != nil {
		t.Errorf("deleting the version: %q, %v", aws.ToString(version.VersionId), aws.ToBool(version.DeleteMarker))
	}

	_, err = client.DeleteObjects(t.Context(), &s3.DeleteObjectsInput{
		Bucket: aws.String("test-delete-missing"), Delete: &types.Delete{Objects: []types.ObjectIdentifier{{Key: key}}},
	})
	assertS3Error(t, err, "NoSuchBucket", http.StatusNotFound)
}

// The tags of CreateMultipartUpload are those of the completed object, and a
// tag set S3 refuses starts no upload.
func TestS3_CreateMultipartUpload_Tagging(t *testing.T) {
	client := newRequestBucket(t, "test-multipart-tags")
	bucket, key := aws.String("test-multipart-tags"), aws.String("key")

	elevenTags, _ := manyTags(11)
	_, err := client.CreateMultipartUpload(t.Context(), &s3.CreateMultipartUploadInput{Bucket: bucket, Key: key, Tagging: aws.String(elevenTags)})
	assertS3Error(t, err, "BadRequest", http.StatusBadRequest)

	upload, err := client.CreateMultipartUpload(t.Context(), &s3.CreateMultipartUploadInput{Bucket: bucket, Key: key, Tagging: aws.String("team=storage")})
	if err != nil {
		t.Fatal(err)
	}

	part, err := client.UploadPart(t.Context(), &s3.UploadPartInput{
		Bucket: bucket, Key: key, UploadId: upload.UploadId, PartNumber: aws.Int32(1), Body: strings.NewReader("data"),
	})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := client.CompleteMultipartUpload(t.Context(), &s3.CompleteMultipartUploadInput{
		Bucket: bucket, Key: key, UploadId: upload.UploadId,
		MultipartUpload: &types.CompletedMultipartUpload{Parts: []types.CompletedPart{{PartNumber: aws.Int32(1), ETag: part.ETag}}},
	}); err != nil {
		t.Fatal(err)
	}

	tagging, err := client.GetObjectTagging(t.Context(), &s3.GetObjectTaggingInput{Bucket: bucket, Key: key})
	if err != nil || len(tagging.TagSet) != 1 || aws.ToString(tagging.TagSet[0].Key) != "team" || aws.ToString(tagging.TagSet[0].Value) != "storage" {
		t.Errorf("GetObjectTagging = %+v, %v, want team=storage", tagging, err)
	}

	head, err := client.HeadObject(t.Context(), &s3.HeadObjectInput{Bucket: bucket, Key: key})
	if err != nil || len(head.Metadata) != 0 {
		t.Errorf("HeadObject Metadata = %v, %v, want none", head.Metadata, err)
	}
}

// A presigned URL stops working when it expires, whatever it asks for.
func TestS3_PresignedURL_ExpiresForEveryOperation(t *testing.T) {
	client := newRequestBucket(t, "test-presigned-expiry")
	putRequestObject(t, client, "test-presigned-expiry", "key", "x")

	presigned := func(target string, signed time.Time) string {
		separator := "?"
		if strings.Contains(target, "?") {
			separator = "&"
		}

		return target + separator + url.Values{
			"X-Amz-Algorithm":     {"AWS4-HMAC-SHA256"},
			"X-Amz-Credential":    {"test/" + signed.Format("20060102") + "/us-east-1/s3/aws4_request"},
			"X-Amz-Date":          {signed.Format("20060102T150405Z")},
			"X-Amz-Expires":       {"60"},
			"X-Amz-SignedHeaders": {"host"},
			"X-Amz-Signature":     {"0000"},
		}.Encode()
	}

	expired := time.Now().UTC().Add(-time.Hour)

	for _, request := range []struct{ method, target string }{
		{http.MethodGet, "/"},
		{http.MethodGet, "/test-presigned-expiry"},
		{http.MethodPut, "/test-presigned-expiry?versioning"},
		{http.MethodGet, "/test-presigned-expiry/key?tagging"},
		{http.MethodDelete, "/test-presigned-expiry/key"},
		{http.MethodPost, "/test-presigned-expiry/key?uploads"},
	} {
		if status, code := sendS3(t, request.method, presigned(request.target, expired), ""); status != http.StatusForbidden || code != "AccessDenied" {
			t.Errorf("expired %s %s = %d %q, want 403 AccessDenied", request.method, request.target, status, code)
		}
	}

	if status, _ := sendS3(t, http.MethodHead, presigned("/test-presigned-expiry/key", expired), ""); status != http.StatusForbidden {
		t.Errorf("expired HEAD = %d, want 403", status)
	}

	if status, code := sendS3(t, http.MethodDelete, presigned("/test-presigned-expiry/key", time.Now().UTC()), ""); status != http.StatusNoContent {
		t.Errorf("DELETE before the expiry = %d %q, want 204", status, code)
	}
}

// postS3 posts body to target with one header, and returns the status and the
// error code of the answer.
func postS3(t *testing.T, target, header, value, body string) (int, string) {
	t.Helper()

	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, testEndpoint()+target, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}

	req.Header.Set(header, value)

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}

	defer resp.Body.Close()

	var answer struct {
		Code string `xml:"Code"`
	}

	_ = xml.NewDecoder(resp.Body).Decode(&answer)

	return resp.StatusCode, answer.Code
}

// DeleteObjects deletes nothing where the request does not have the digest it
// declares.
func TestS3_DeleteObjects_Digests(t *testing.T) {
	client := newRequestBucket(t, "test-delete-digests")
	putRequestObject(t, client, "test-delete-digests", "key", "x")

	const document = "<Delete><Object><Key>key</Key></Object></Delete>"

	// The digests of no data.
	for header, value := range map[string]string{"Content-MD5": "1B2M2Y8AsgTpgAmY7PhCfg==", "x-amz-checksum-crc32": "AAAAAA=="} {
		if status, code := postS3(t, "/test-delete-digests?delete", header, value, document); status != http.StatusBadRequest || code != "BadDigest" {
			t.Errorf("DeleteObjects with a wrong %s = %d %q, want 400 BadDigest", header, status, code)
		}
	}

	if _, err := client.HeadObject(t.Context(), &s3.HeadObjectInput{Bucket: aws.String("test-delete-digests"), Key: aws.String("key")}); err != nil {
		t.Errorf("a refused DeleteObjects deleted the object: %v", err)
	}
}

// CompleteMultipartUpload holds the upload to the checksums the request
// declares of its parts and of the object, and its body to Content-MD5.
func TestS3_CompleteMultipartUpload_Checksums(t *testing.T) {
	client := newRequestBucket(t, "test-complete-checksums")
	bucket := aws.String("test-complete-checksums")

	start := func(key string, algorithm types.ChecksumAlgorithm) *s3.CompleteMultipartUploadInput {
		upload, err := client.CreateMultipartUpload(t.Context(), &s3.CreateMultipartUploadInput{Bucket: bucket, Key: aws.String(key), ChecksumAlgorithm: algorithm})
		if err != nil {
			t.Fatal(err)
		}

		part, err := client.UploadPart(t.Context(), &s3.UploadPartInput{
			Bucket: bucket, Key: aws.String(key), UploadId: upload.UploadId, PartNumber: aws.Int32(1), Body: strings.NewReader("data"),
		})
		if err != nil {
			t.Fatal(err)
		}

		return &s3.CompleteMultipartUploadInput{
			Bucket: bucket, Key: aws.String(key), UploadId: upload.UploadId,
			MultipartUpload: &types.CompletedMultipartUpload{Parts: []types.CompletedPart{{PartNumber: aws.Int32(1), ETag: part.ETag}}},
		}
	}
	complete := func(input *s3.CompleteMultipartUploadInput) error {
		_, err := client.CompleteMultipartUpload(t.Context(), input)

		return err
	}

	crc := func(data []byte) []byte { return binary.BigEndian.AppendUint32(nil, crc32.ChecksumIEEE(data)) }
	sum := sha256.Sum256([]byte("data"))
	composite := sha256.Sum256(sum[:])
	encode := base64.StdEncoding.EncodeToString

	input := start("composite", types.ChecksumAlgorithmCrc32)

	input.ChecksumCRC32 = aws.String("AAAAAA==")
	assertS3Error(t, complete(input), "BadDigest", http.StatusBadRequest)

	input.ChecksumCRC32 = aws.String("AAAA")
	assertS3Error(t, complete(input), "InvalidRequest", http.StatusBadRequest)

	input.ChecksumCRC32 = nil
	input.MultipartUpload.Parts[0].ChecksumCRC32 = aws.String("AAAAAA==")
	assertS3Error(t, complete(input), "InvalidPart", http.StatusBadRequest)

	target := "/test-complete-checksums/composite?uploadId=" + aws.ToString(input.UploadId)
	if status, code := postS3(t, target, "Content-MD5", "1B2M2Y8AsgTpgAmY7PhCfg==", "<CompleteMultipartUpload/>"); status != http.StatusBadRequest || code != "BadDigest" {
		t.Errorf("a wrong Content-MD5 = %d %q, want 400 BadDigest", status, code)
	}

	input.ChecksumCRC32 = aws.String(encode(crc(crc([]byte("data")))) + "-1")
	input.MultipartUpload.Parts[0].ChecksumCRC32 = aws.String(encode(crc([]byte("data"))))

	if err := complete(input); err != nil {
		t.Errorf("composite CRC32: %v", err)
	}

	full := start("full", types.ChecksumAlgorithmCrc32)
	full.ChecksumCRC32 = aws.String(encode(crc([]byte("data"))))

	if err := complete(full); err != nil {
		t.Errorf("full object CRC32: %v", err)
	}

	sha := start("sha", types.ChecksumAlgorithmSha256)
	sha.ChecksumSHA256 = aws.String(encode(composite[:]))

	if err := complete(sha); err != nil {
		t.Errorf("composite SHA256: %v", err)
	}

	// An upload that declared no algorithm takes a CRC32 unchecked, and refuses
	// the algorithms that must be declared.
	undeclared := start("undeclared", "")
	target = "/test-complete-checksums/undeclared?uploadId=" + aws.ToString(undeclared.UploadId)
	document := "<CompleteMultipartUpload><Part><PartNumber>1</PartNumber><ETag>" +
		aws.ToString(undeclared.MultipartUpload.Parts[0].ETag) + "</ETag></Part></CompleteMultipartUpload>"

	if status, code := postS3(t, target, "x-amz-checksum-sha512", encode(make([]byte, 64)), document); status != http.StatusBadRequest || code != "InvalidRequest" {
		t.Errorf("an undeclared SHA512 = %d %q, want 400 InvalidRequest", status, code)
	}

	undeclared.ChecksumCRC32 = aws.String("AAAAAA==")

	if err := complete(undeclared); err != nil {
		t.Errorf("an undeclared CRC32: %v", err)
	}
}
