//go:build integration

package integration

import (
	"fmt"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/sivchari/golden"
)

func TestS3_ListMultipartUploads_Delimiter(t *testing.T) {
	client := newS3Client(t)
	bucket := createPagingBucket(t, client, "test-upload-delimiter")

	for _, key := range []string{"photos/2006/January/a.jpg", "photos/2006/February/b.jpg", "sample.jpg", "videos/c.mp4"} {
		startPagingUpload(t, client, bucket, key)
	}

	// read lists the pages of a query, following the markers to the end.
	read := func(input s3.ListMultipartUploadsInput) []string {
		input.Bucket = aws.String(bucket)

		var pages []string

		for len(pages) < maxS3Pages {
			out, err := client.ListMultipartUploads(t.Context(), &input)
			if err != nil {
				t.Fatal(err)
			}

			var keys, prefixes []string
			for _, upload := range out.Uploads {
				keys = append(keys, aws.ToString(upload.Key))
			}

			for _, prefix := range out.CommonPrefixes {
				prefixes = append(prefixes, aws.ToString(prefix.Prefix))
			}

			pages = append(pages, fmt.Sprintf("prefix=%s delimiter=%s uploads=%s commonPrefixes=%s truncated=%t nextKey=%s",
				aws.ToString(out.Prefix), aws.ToString(out.Delimiter), strings.Join(keys, ","),
				strings.Join(prefixes, ","), aws.ToBool(out.IsTruncated), aws.ToString(out.NextKeyMarker)))

			if !aws.ToBool(out.IsTruncated) {
				break
			}

			input.KeyMarker, input.UploadIdMarker = out.NextKeyMarker, out.NextUploadIdMarker
		}

		return pages
	}

	golden.New(t, golden.WithIgnoreOrder(false)).Assert(t.Name(), map[string][]string{
		"root":        read(s3.ListMultipartUploadsInput{Delimiter: aws.String("/")}),
		"pagesOfOne":  read(s3.ListMultipartUploadsInput{Delimiter: aws.String("/"), MaxUploads: aws.Int32(1)}),
		"belowPrefix": read(s3.ListMultipartUploadsInput{Delimiter: aws.String("/"), Prefix: aws.String("photos/2006/")}),
		"noDelimiter": read(s3.ListMultipartUploadsInput{Prefix: aws.String("photos/")}),
	})
}
