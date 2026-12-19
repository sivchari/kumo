package s3control

import (
	"errors"
	"strings"
	"testing"
)

const testBucket = "my-bucket"

func TestParseResourceARN(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		arn        string
		wantKind   resourceKind
		wantBucket string
	}{
		{name: "bucket", arn: "arn:aws:s3:::" + testBucket, wantKind: resourceBucket, wantBucket: testBucket},
		{name: "bucket in another partition", arn: "arn:aws-cn:s3:::" + testBucket, wantKind: resourceBucket, wantBucket: testBucket},
		{name: "object", arn: "arn:aws:s3:::" + testBucket + "/key", wantKind: resourceInvalid},
		{name: "empty bucket", arn: "arn:aws:s3:::", wantKind: resourceInvalid},
		{name: "regional bucket form", arn: "arn:aws:s3:us-east-1:123456789012:bucket/" + testBucket, wantKind: resourceInvalid},
		{name: "access point", arn: "arn:aws:s3:us-east-1:123456789012:accesspoint/ap", wantKind: resourceUnsupported},
		{name: "job", arn: "arn:aws:s3:us-east-1:123456789012:job/abc", wantKind: resourceUnsupported},
		{name: "directory bucket", arn: "arn:aws:s3express:us-east-1:123456789012:bucket/b--usw2-az1--x-s3", wantKind: resourceUnsupported},
		{name: "other service", arn: "arn:aws:sqs:us-east-1:123456789012:queue", wantKind: resourceInvalid},
		{name: "not an ARN", arn: "my-bucket", wantKind: resourceInvalid},
		{name: "too few fields", arn: "arn:aws:s3", wantKind: resourceInvalid},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			kind, bucket := parseResourceARN(tt.arn)
			if kind != tt.wantKind || bucket != tt.wantBucket {
				t.Errorf("parseResourceARN(%q) = (%v, %q), want (%v, %q)", tt.arn, kind, bucket, tt.wantKind, tt.wantBucket)
			}
		})
	}
}

func TestValidateTags(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		tags     []Tag
		wantCode string
	}{
		{name: "valid", tags: []Tag{{Key: "good.key:1", Value: "a b=c+d@e/f"}}},
		{name: "empty value", tags: []Tag{{Key: "k"}}},
		{name: "unicode", tags: []Tag{{Key: "キー", Value: "値"}}},
		{name: "empty key", tags: []Tag{{Key: "", Value: "v"}}, wantCode: ErrInvalidTag},
		{name: "key with hash", tags: []Tag{{Key: "bad#key", Value: "x"}}, wantCode: ErrInvalidTag},
		{name: "value with asterisk", tags: []Tag{{Key: "k", Value: "a*"}}, wantCode: ErrInvalidTag},
		{name: "key too long", tags: []Tag{{Key: strings.Repeat("k", maxTagKeyLen+1), Value: "v"}}, wantCode: ErrInvalidTag},
		{name: "value too long", tags: []Tag{{Key: "k", Value: strings.Repeat("v", maxTagValueLen+1)}}, wantCode: ErrInvalidTag},
		{name: "duplicate key", tags: []Tag{{Key: "k", Value: "1"}, {Key: "k", Value: "2"}}, wantCode: ErrInvalidTag},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			err := validateTags(tt.tags)

			if tt.wantCode == "" {
				if err != nil {
					t.Fatalf("validateTags() = %v, want nil", err)
				}

				return
			}

			var apiErr *Error
			if !errors.As(err, &apiErr) || apiErr.Code != tt.wantCode {
				t.Fatalf("validateTags() = %v, want code %s", err, tt.wantCode)
			}
		})
	}
}
