//go:build integration

package integration

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	v4 "github.com/aws/aws-sdk-go-v2/aws/signer/v4"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatch"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatch/types"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/smithy-go/middleware"
	smithyhttp "github.com/aws/smithy-go/transport/http"
	"github.com/sivchari/golden"
)

// compressedNamespace holds one metric for each protocol that reached kumo.
const compressedNamespace = "Kumo/Compressed"

func gzipBytes(t *testing.T, plain string) []byte {
	t.Helper()

	var compressed bytes.Buffer

	writer := gzip.NewWriter(&compressed)
	if _, err := writer.Write([]byte(plain)); err != nil {
		t.Fatal(err)
	}

	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}

	return compressed.Bytes()
}

// recordContentEncoding is an SDK option that keeps the Content-Encoding of the
// last compressed request as it is sent.
func recordContentEncoding(sent *string) func(*middleware.Stack) error {
	return func(stack *middleware.Stack) error {
		return stack.Finalize.Add(middleware.FinalizeMiddlewareFunc("recordContentEncoding", func(
			ctx context.Context, in middleware.FinalizeInput, next middleware.FinalizeHandler,
		) (middleware.FinalizeOutput, middleware.Metadata, error) {
			if request, ok := in.Request.(*smithyhttp.Request); ok && request.Header.Get("Content-Encoding") != "" {
				*sent = request.Header.Get("Content-Encoding")
			}

			return next.HandleFinalize(ctx, in)
		}), middleware.After)
	}
}

// postCompressedCloudWatch sends a SigV4-signed request whose body is gzip, as
// the CloudWatch agent sends PutMetricData, and returns the status.
func postCompressedCloudWatch(t *testing.T, header http.Header, body string) int {
	t.Helper()

	compressed := gzipBytes(t, body)

	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, testEndpoint()+"/", bytes.NewReader(compressed))
	if err != nil {
		t.Fatal(err)
	}

	req.Header = header
	req.Header.Set("Content-Encoding", "gzip")

	creds, err := awsConfig(t).Credentials.Retrieve(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	sum := sha256.Sum256(compressed)
	if err := v4.NewSigner().SignHTTP(t.Context(), creds, req, hex.EncodeToString(sum[:]), "monitoring", testRegion(), time.Now()); err != nil {
		t.Fatal(err)
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	if _, err := io.Copy(io.Discard, resp.Body); err != nil {
		t.Fatal(err)
	}

	return resp.StatusCode
}

func TestCloudWatch_CompressedPutMetricData(t *testing.T) {
	// The SDK compresses PutMetricData by itself from 10,240 bytes on.
	var contentEncoding string

	client := cloudwatch.NewFromConfig(awsConfig(t), func(o *cloudwatch.Options) {
		o.BaseEndpoint = aws.String(testEndpoint())
		o.APIOptions = append(o.APIOptions, recordContentEncoding(&contentEncoding))
	})

	data := make([]types.MetricDatum, 100)
	for i := range data {
		data[i] = types.MetricDatum{
			MetricName: aws.String("CBOR"),
			Value:      aws.Float64(1),
			Dimensions: []types.Dimension{{Name: aws.String("Host"), Value: aws.String(strings.Repeat("h", 100) + fmt.Sprint(i%2))}},
		}
	}

	_, cborErr := client.PutMetricData(t.Context(), &cloudwatch.PutMetricDataInput{
		Namespace:  aws.String(compressedNamespace),
		MetricData: data,
	})

	queryStatus := postCompressedCloudWatch(t, http.Header{
		"Content-Type": {"application/x-www-form-urlencoded"},
		"User-Agent":   {"aws-sdk-go-v2/1.0.0 api/cloudwatch#1.0.0"},
	}, "Action=PutMetricData&Version=2010-08-01&Namespace=Kumo%2FCompressed&MetricData.member.1.MetricName=Query&MetricData.member.1.Value=1")

	jsonStatus := postCompressedCloudWatch(t, http.Header{
		"Content-Type": {"application/x-amz-json-1.0"},
		"X-Amz-Target": {"GraniteServiceVersion20100801.PutMetricData"},
	}, `{"Namespace":"Kumo/Compressed","MetricData":[{"MetricName":"JSON","Value":1}]}`)

	listed, err := client.ListMetrics(t.Context(), &cloudwatch.ListMetricsInput{Namespace: aws.String(compressedNamespace)})
	if err != nil {
		t.Fatal(err)
	}

	stored := []string{}
	for _, metric := range listed.Metrics {
		stored = append(stored, aws.ToString(metric.MetricName))
	}

	slices.Sort(stored)

	golden.New(t).Assert(t.Name(), map[string]any{
		"sdkContentEncoding": contentEncoding,
		"cbor":               dynamoDBOutcome(t, cborErr),
		"queryStatus":        queryStatus,
		"jsonStatus":         jsonStatus,
		"storedMetricNames":  slices.Compact(stored),
	})
}

// The gzip encoding of an S3 object is part of the object: kumo must store the
// bytes as they were sent, whether or not they are gzip at all.
func TestS3_GzipEncodedObjectStaysAsSent(t *testing.T) {
	var contentEncoding string

	client := s3.NewFromConfig(awsConfig(t), func(o *s3.Options) {
		o.BaseEndpoint = aws.String(testEndpoint())
		o.UsePathStyle = true
		o.APIOptions = append(o.APIOptions, recordContentEncoding(&contentEncoding))
	})
	bucket := "test-gzip-encoded-object"
	if _, err := client.CreateBucket(t.Context(), &s3.CreateBucketInput{Bucket: aws.String(bucket)}); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteBucket(context.Background(), &s3.DeleteBucketInput{Bucket: aws.String(bucket)})
	})

	got := map[string]any{}

	for key, body := range map[string][]byte{
		"compressed": gzipBytes(t, "hello"),
		"plain":      []byte("not gzip despite the header"),
	} {
		t.Cleanup(func() {
			_, _ = client.DeleteObject(context.Background(), &s3.DeleteObjectInput{Bucket: aws.String(bucket), Key: aws.String(key)})
		})

		if _, err := client.PutObject(t.Context(), &s3.PutObjectInput{
			Bucket:          aws.String(bucket),
			Key:             aws.String(key),
			Body:            bytes.NewReader(body),
			ContentEncoding: aws.String("gzip"),
		}); err != nil {
			t.Fatal(err)
		}

		object, err := client.GetObject(t.Context(), &s3.GetObjectInput{Bucket: aws.String(bucket), Key: aws.String(key)})
		if err != nil {
			t.Fatal(err)
		}

		read, err := io.ReadAll(object.Body)
		if err != nil {
			t.Fatal(err)
		}

		if err := object.Body.Close(); err != nil {
			t.Fatal(err)
		}

		got[key] = bytes.Equal(read, body)
	}

	golden.New(t).Assert(t.Name(), map[string]any{
		"sentContentEncoding": contentEncoding,
		"sameBytesRead":       got,
	})
}
