package cligen

import (
	"reflect"
	"testing"
)

func TestSetFieldsFromKV_KeySpellings(t *testing.T) {
	t.Parallel()

	type destination struct {
		S3Bucket *string
	}

	for _, key := range []string{"s3-bucket", "s-3-bucket", "S3Bucket", "s3bucket"} {
		t.Run(key, func(t *testing.T) {
			t.Parallel()

			var got destination
			if err := SetFieldsFromKV(reflect.ValueOf(&got).Elem(), key+"=logs"); err != nil {
				t.Fatalf("SetFieldsFromKV: %v", err)
			}

			if got.S3Bucket == nil || *got.S3Bucket != "logs" {
				t.Errorf("S3Bucket = %v, want logs", got.S3Bucket)
			}
		})
	}
}
