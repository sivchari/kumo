package cligen

import (
	"reflect"
	"testing"
)

// A structure flag such as firehose put-record --record also takes the JSON
// form of the AWS CLI, whose values may hold the separators of key=value.
func TestSetFieldsFromKV_JSONObject(t *testing.T) {
	t.Parallel()

	type record struct {
		Data []byte
		Note *string
	}

	var got record
	if err := SetFieldsFromKV(reflect.ValueOf(&got).Elem(), `{"Data":"aGVsbG8=","Note":"a=1,b=2"}`); err != nil {
		t.Fatalf("SetFieldsFromKV: %v", err)
	}

	if string(got.Data) != "hello" || got.Note == nil || *got.Note != "a=1,b=2" {
		t.Errorf("record = %q, %v, want hello and a=1,b=2", got.Data, got.Note)
	}

	// A misspelt member would otherwise be dropped without a word.
	if err := SetFieldsFromKV(reflect.ValueOf(&record{}).Elem(), `{"Dtaa":"aGVsbG8="}`); err == nil {
		t.Error("unknown member was accepted")
	}
}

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
