//go:build integration

package integration

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/sivchari/golden"
)

// maxS3Pages bounds a pagination loop, so that markers which never end it fail
// the test instead of hanging it.
const maxS3Pages = 20

func TestS3_ListMultipartUploadsPaging(t *testing.T) {
	client := newS3Client(t)
	bucket := createPagingBucket(t, client, "test-paging-uploads")

	// The names say in which order the uploads of one key were started.
	names := map[string]string{}

	for _, upload := range []struct{ key, name string }{{"b", "b"}, {"a", "a1"}, {"c", "c"}, {"a", "a2"}} {
		id := startPagingUpload(t, client, bucket, upload.key)
		names[id] = upload.name
	}

	readings := map[string][]string{}

	for name, limit := range map[string]int32{"pagesOfOne": 1, "pagesOfTwo": 2, "oneMoreThanPage": 3, "exactPage": 4} {
		readings[name] = readUploads(t, client, bucket, names, limit, nil)
	}

	// The upload the markers name is gone by the time they are used.
	readings["markerAborted"] = readUploads(t, client, bucket, names, 1, func(page int, key, id string) {
		if page == 0 {
			abortPagingUpload(t, client, bucket, key, id)
		}
	})

	for name, limit := range map[string]int32{"max0": 0, "max1001": 1001} {
		out, err := client.ListMultipartUploads(t.Context(), &s3.ListMultipartUploadsInput{
			Bucket:     aws.String(bucket),
			MaxUploads: aws.Int32(limit),
		})
		if err != nil {
			t.Fatal(err)
		}

		readings[name] = []string{fmt.Sprintf("maxUploads=%d uploads=%d truncated=%t",
			aws.ToInt32(out.MaxUploads), len(out.Uploads), aws.ToBool(out.IsTruncated))}
	}

	golden.New(t, golden.WithIgnoreOrder(false)).Assert(t.Name(), readings)

	_, err := client.ListMultipartUploads(t.Context(), &s3.ListMultipartUploadsInput{
		Bucket:     aws.String(bucket),
		MaxUploads: aws.Int32(-1),
	})
	assertAPIErrorCode(t, err, "InvalidArgument")
}

// TestS3_MultipartNextMarkers checks the next markers of pages that nothing
// follows: they name the last entry, and nothing on a page without entries.
func TestS3_MultipartNextMarkers(t *testing.T) {
	client := newS3Client(t)
	bucket := createPagingBucket(t, client, "test-next-markers")
	names := map[string]string{"": ""}
	readings := map[string]string{}

	uploads := func(name string, keyMarker *string) {
		out, err := client.ListMultipartUploads(t.Context(), &s3.ListMultipartUploadsInput{
			Bucket: aws.String(bucket), KeyMarker: keyMarker,
		})
		if err != nil {
			t.Fatal(err)
		}

		readings[name] = fmt.Sprintf("truncated=%t nextKey=%s nextUpload=%s", aws.ToBool(out.IsTruncated),
			aws.ToString(out.NextKeyMarker), names[aws.ToString(out.NextUploadIdMarker)])
	}

	uploads("noUploads", nil)

	id := startPagingUpload(t, client, bucket, "a")
	names[id] = "first"
	last := startPagingUpload(t, client, bucket, "b")
	names[last] = "last"

	uploads("allUploads", nil)
	uploads("pastLastUpload", aws.String("b"))

	parts := func(name string, marker *string) {
		out, err := client.ListParts(t.Context(), &s3.ListPartsInput{
			Bucket: aws.String(bucket), Key: aws.String("a"), UploadId: aws.String(id), PartNumberMarker: marker,
		})
		if err != nil {
			t.Fatal(err)
		}

		readings[name] = fmt.Sprintf("truncated=%t marker=%s next=%s", aws.ToBool(out.IsTruncated),
			aws.ToString(out.PartNumberMarker), aws.ToString(out.NextPartNumberMarker))
	}

	parts("noParts", nil)

	for _, number := range []int32{1, 3} {
		_, err := client.UploadPart(t.Context(), &s3.UploadPartInput{
			Bucket: aws.String(bucket), Key: aws.String("a"), UploadId: aws.String(id),
			PartNumber: aws.Int32(number), Body: strings.NewReader("part"),
		})
		if err != nil {
			t.Fatal(err)
		}
	}

	parts("allParts", nil)
	parts("pastLastPart", aws.String("10"))

	golden.New(t).Assert(t.Name(), readings)
}

func TestS3_ListObjectVersionsPaging(t *testing.T) {
	client := newS3Client(t)
	bucket := createPagingBucket(t, client, "test-paging-versions")
	enablePagingVersioning(t, client, bucket)

	names := map[string]string{}

	for _, object := range []struct{ key, name string }{
		{"a", "a1"},
		{"a", "a2"},
		{"a", "a3"},
		{"b/1", "b1"},
		{"b/2", "b2"},
		{"c", "c1"},
		{"d", "d1"},
	} {
		out, err := client.PutObject(t.Context(), &s3.PutObjectInput{
			Bucket: aws.String(bucket),
			Key:    aws.String(object.key),
			Body:   strings.NewReader("x"),
		})
		if err != nil {
			t.Fatal(err)
		}

		names[aws.ToString(out.VersionId)] = object.name
	}

	marker, err := client.DeleteObject(t.Context(), &s3.DeleteObjectInput{Bucket: aws.String(bucket), Key: aws.String("c")})
	if err != nil {
		t.Fatal(err)
	}

	names[aws.ToString(marker.VersionId)] = "cDeleted"

	readings := map[string][]string{}

	for name, limit := range map[string]int32{"pagesOfTwo": 2, "oneMoreThanPage": 6, "exactPage": 7} {
		input := s3.ListObjectVersionsInput{
			Bucket:    aws.String(bucket),
			Delimiter: aws.String("/"),
			MaxKeys:   aws.Int32(limit),
		}
		readings[name] = readVersions(t, client, input, names, nil)
	}

	for name, limit := range map[string]int32{"max0": 0, "max1001": 1001} {
		out, err := client.ListObjectVersions(t.Context(), &s3.ListObjectVersionsInput{
			Bucket:  aws.String(bucket),
			MaxKeys: aws.Int32(limit),
		})
		if err != nil {
			t.Fatal(err)
		}

		readings[name] = []string{fmt.Sprintf("maxKeys=%d versions=%d truncated=%t",
			aws.ToInt32(out.MaxKeys), len(out.Versions), aws.ToBool(out.IsTruncated))}
	}

	// Emptying a bucket deletes each page before the next one is listed, so the
	// version the markers name no longer exists.
	input := s3.ListObjectVersionsInput{Bucket: aws.String(bucket), MaxKeys: aws.Int32(2)}
	readings["deletingEachPage"] = readVersions(t, client, input, names, func(page []types.ObjectIdentifier) {
		for _, object := range page {
			deletePagingVersion(t, client, bucket, object)
		}
	})

	golden.New(t, golden.WithIgnoreOrder(false)).Assert(t.Name(), readings)

	// A key marker alone resumes after every version of that key.
	kept, err := client.PutObject(t.Context(), &s3.PutObjectInput{Bucket: aws.String(bucket), Key: aws.String("e"), Body: strings.NewReader("x")})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteObject(context.Background(), &s3.DeleteObjectInput{Bucket: aws.String(bucket), Key: aws.String("e"), VersionId: kept.VersionId})
	})

	after, err := client.ListObjectVersions(t.Context(), &s3.ListObjectVersionsInput{Bucket: aws.String(bucket), KeyMarker: aws.String("e")})
	if err != nil || len(after.Versions) != 0 {
		t.Errorf("versions after key marker e = %v (err %v), want none", after, err)
	}

	for name, invalid := range map[string]*s3.ListObjectVersionsInput{
		"negative max-keys": {Bucket: aws.String(bucket), MaxKeys: aws.Int32(-1)},
		"version marker without key marker": {
			Bucket: aws.String(bucket), VersionIdMarker: aws.String("v1"),
		},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := client.ListObjectVersions(t.Context(), invalid)
			assertAPIErrorCode(t, err, "InvalidArgument")
		})
	}
}

func TestS3_ListPartsPaging(t *testing.T) {
	client := newS3Client(t)
	bucket := createPagingBucket(t, client, "test-paging-parts")
	id := startPagingUpload(t, client, bucket, "object")

	for _, number := range []int32{3, 1, 5} {
		_, err := client.UploadPart(t.Context(), &s3.UploadPartInput{
			Bucket:     aws.String(bucket),
			Key:        aws.String("object"),
			UploadId:   aws.String(id),
			PartNumber: aws.Int32(number),
			Body:       strings.NewReader("part"),
		})
		if err != nil {
			t.Fatal(err)
		}
	}

	input := s3.ListPartsInput{Bucket: aws.String(bucket), Key: aws.String("object"), UploadId: aws.String(id)}
	readings := map[string][]string{}

	// The paginator leaves out a limit of zero.
	none := input
	none.MaxParts = aws.Int32(0)

	out, err := client.ListParts(t.Context(), &none)
	if err != nil {
		t.Fatal(err)
	}

	readings["max0"] = []string{fmt.Sprintf("maxParts=%d parts=%d truncated=%t",
		aws.ToInt32(out.MaxParts), len(out.Parts), aws.ToBool(out.IsTruncated))}

	for name, limit := range map[string]int32{"pagesOfOne": 1, "oneMoreThanPage": 2, "exactPage": 3, "max1001": 1001} {
		paged := input
		paged.MaxParts = aws.Int32(limit)

		paginator := s3.NewListPartsPaginator(client, &paged)
		for paginator.HasMorePages() && len(readings[name]) < maxS3Pages {
			out, err := paginator.NextPage(t.Context())
			if err != nil {
				t.Fatal(err)
			}

			numbers := make([]string, 0, len(out.Parts))
			for _, part := range out.Parts {
				numbers = append(numbers, strconv.Itoa(int(aws.ToInt32(part.PartNumber))))
			}

			readings[name] = append(readings[name], fmt.Sprintf("maxParts=%d parts=%s truncated=%t",
				aws.ToInt32(out.MaxParts), strings.Join(numbers, ","), aws.ToBool(out.IsTruncated)))
		}
	}

	golden.New(t, golden.WithIgnoreOrder(false)).Assert(t.Name(), readings)

	invalid := input
	invalid.PartNumberMarker = aws.String("not-a-number")

	_, err = client.ListParts(t.Context(), &invalid)
	assertAPIErrorCode(t, err, "InvalidArgument")
}

func TestS3_ListObjectsMaxKeys(t *testing.T) {
	const stored = 1001

	client := newS3Client(t)
	bucket := createPagingBucket(t, client, "test-paging-max-keys")

	for i := range stored {
		key := fmt.Sprintf("key-%04d", i)

		_, err := client.PutObject(t.Context(), &s3.PutObjectInput{
			Bucket: aws.String(bucket),
			Key:    aws.String(key),
			Body:   strings.NewReader(""),
		})
		if err != nil {
			t.Fatal(err)
		}

		t.Cleanup(func() {
			_, _ = client.DeleteObject(context.Background(), &s3.DeleteObjectInput{
				Bucket: aws.String(bucket), Key: aws.String(key),
			})
		})
	}

	readings := map[string]string{}

	for name, limit := range map[string]int32{"max0": 0, "max999": 999, "max1001": 1001} {
		v2, err := client.ListObjectsV2(t.Context(), &s3.ListObjectsV2Input{
			Bucket: aws.String(bucket), MaxKeys: aws.Int32(limit),
		})
		if err != nil {
			t.Fatal(err)
		}

		v1, err := client.ListObjects(t.Context(), &s3.ListObjectsInput{
			Bucket: aws.String(bucket), MaxKeys: aws.Int32(limit),
		})
		if err != nil {
			t.Fatal(err)
		}

		readings[name+" v2"] = fmt.Sprintf("maxKeys=%d keys=%d truncated=%t",
			aws.ToInt32(v2.MaxKeys), len(v2.Contents), aws.ToBool(v2.IsTruncated))
		readings[name+" v1"] = fmt.Sprintf("maxKeys=%d keys=%d truncated=%t",
			aws.ToInt32(v1.MaxKeys), len(v1.Contents), aws.ToBool(v1.IsTruncated))
	}

	golden.New(t).Assert(t.Name(), readings)

	_, err := client.ListObjectsV2(t.Context(), &s3.ListObjectsV2Input{Bucket: aws.String(bucket), MaxKeys: aws.Int32(-1)})
	assertAPIErrorCode(t, err, "InvalidArgument")

	_, err = client.ListObjects(t.Context(), &s3.ListObjectsInput{Bucket: aws.String(bucket), MaxKeys: aws.Int32(-1)})
	assertAPIErrorCode(t, err, "InvalidArgument")
}

func TestS3_ListBucketsPaging(t *testing.T) {
	const prefix = "test-paging-buckets-"

	client := newS3Client(t)
	for _, name := range []string{"c", "a", "b"} {
		createPagingBucket(t, client, prefix+name)
	}

	// A bucket the prefix leaves out.
	createPagingBucket(t, client, "test-paging-zz-other")

	readings := map[string][]string{}

	for name, limit := range map[string]int32{"pagesOfOne": 1, "oneMoreThanPage": 2, "exactPage": 3, "noLimit": 0} {
		input := &s3.ListBucketsInput{Prefix: aws.String(prefix)}
		if limit > 0 {
			input.MaxBuckets = aws.Int32(limit)
		}

		for len(readings[name]) < maxS3Pages {
			out, err := client.ListBuckets(t.Context(), input)
			if err != nil {
				t.Fatal(err)
			}

			page := make([]string, 0, len(out.Buckets))
			for _, bucket := range out.Buckets {
				page = append(page, aws.ToString(bucket.Name))
			}

			readings[name] = append(readings[name], fmt.Sprintf("prefix=%s buckets=%s more=%t",
				aws.ToString(out.Prefix), strings.Join(page, ","), out.ContinuationToken != nil))

			if out.ContinuationToken == nil {
				break
			}

			input.ContinuationToken = out.ContinuationToken
		}
	}

	golden.New(t, golden.WithIgnoreOrder(false)).Assert(t.Name(), readings)

	for name, invalid := range map[string]*s3.ListBucketsInput{
		"max-buckets 0":     {MaxBuckets: aws.Int32(0)},
		"max-buckets 10001": {MaxBuckets: aws.Int32(10001)},
		"bad token":         {ContinuationToken: aws.String("not a token!")},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := client.ListBuckets(t.Context(), invalid)
			assertAPIErrorCode(t, err, "InvalidArgument")
		})
	}
}

func createPagingBucket(t *testing.T, client *s3.Client, name string) string {
	t.Helper()

	_, err := client.CreateBucket(t.Context(), &s3.CreateBucketInput{Bucket: aws.String(name)})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteBucket(context.Background(), &s3.DeleteBucketInput{Bucket: aws.String(name)})
	})

	return name
}

func enablePagingVersioning(t *testing.T, client *s3.Client, bucket string) {
	t.Helper()

	_, err := client.PutBucketVersioning(t.Context(), &s3.PutBucketVersioningInput{
		Bucket: aws.String(bucket),
		VersioningConfiguration: &types.VersioningConfiguration{
			Status: types.BucketVersioningStatusEnabled,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
}

func startPagingUpload(t *testing.T, client *s3.Client, bucket, key string) string {
	t.Helper()

	out, err := client.CreateMultipartUpload(t.Context(), &s3.CreateMultipartUploadInput{
		Bucket: aws.String(bucket),
		Key:    aws.String(key),
	})
	if err != nil {
		t.Fatal(err)
	}

	id := aws.ToString(out.UploadId)
	t.Cleanup(func() { abortPagingUpload(t, client, bucket, key, id) })

	return id
}

// abortPagingUpload aborts an upload, ignoring that it may be gone already.
func abortPagingUpload(t *testing.T, client *s3.Client, bucket, key, id string) {
	t.Helper()

	_, _ = client.AbortMultipartUpload(context.Background(), &s3.AbortMultipartUploadInput{
		Bucket: aws.String(bucket), Key: aws.String(key), UploadId: aws.String(id),
	})
}

// readUploads follows the upload markers to the end. after runs with the last
// upload of each page before the next one is listed.
func readUploads(
	t *testing.T, client *s3.Client, bucket string, names map[string]string, limit int32,
	after func(page int, key, id string),
) []string {
	t.Helper()

	input := &s3.ListMultipartUploadsInput{Bucket: aws.String(bucket), MaxUploads: aws.Int32(limit)}

	var pages []string

	for len(pages) < maxS3Pages {
		out, err := client.ListMultipartUploads(t.Context(), input)
		if err != nil {
			t.Fatal(err)
		}

		page := make([]string, 0, len(out.Uploads))
		for _, upload := range out.Uploads {
			page = append(page, names[aws.ToString(upload.UploadId)])
		}

		pages = append(pages, strings.Join(page, ","))

		if after != nil && len(out.Uploads) > 0 {
			last := out.Uploads[len(out.Uploads)-1]
			after(len(pages)-1, aws.ToString(last.Key), aws.ToString(last.UploadId))
		}

		if !aws.ToBool(out.IsTruncated) {
			break
		}

		input.KeyMarker = out.NextKeyMarker
		input.UploadIdMarker = out.NextUploadIdMarker
	}

	return pages
}

// readVersions follows the version markers to the end. Each page is written as
// its entries in key order, an asterisk marking the latest version of a key.
// after runs with the versions of each page before the next one is listed.
func readVersions(
	t *testing.T, client *s3.Client, input s3.ListObjectVersionsInput, names map[string]string,
	after func([]types.ObjectIdentifier),
) []string {
	t.Helper()

	var pages []string

	for len(pages) < maxS3Pages {
		out, err := client.ListObjectVersions(t.Context(), &input)
		if err != nil {
			t.Fatal(err)
		}

		var (
			entries []string
			objects []types.ObjectIdentifier
		)

		add := func(key, id *string, latest *bool) {
			entry := names[aws.ToString(id)]
			if aws.ToBool(latest) {
				entry += "*"
			}

			entries = append(entries, entry)
			objects = append(objects, types.ObjectIdentifier{Key: key, VersionId: id})
		}

		for _, version := range out.Versions {
			add(version.Key, version.VersionId, version.IsLatest)
		}

		for _, marker := range out.DeleteMarkers {
			add(marker.Key, marker.VersionId, marker.IsLatest)
		}

		for _, prefix := range out.CommonPrefixes {
			entries = append(entries, aws.ToString(prefix.Prefix))
		}

		slices.Sort(entries)
		pages = append(pages, strings.Join(entries, ","))

		if after != nil {
			after(objects)
		}

		if !aws.ToBool(out.IsTruncated) {
			break
		}

		input.KeyMarker = out.NextKeyMarker
		input.VersionIdMarker = out.NextVersionIdMarker
	}

	return pages
}

func deletePagingVersion(t *testing.T, client *s3.Client, bucket string, object types.ObjectIdentifier) {
	t.Helper()

	_, err := client.DeleteObject(t.Context(), &s3.DeleteObjectInput{
		Bucket: aws.String(bucket), Key: object.Key, VersionId: object.VersionId,
	})
	if err != nil {
		t.Fatal(err)
	}
}
