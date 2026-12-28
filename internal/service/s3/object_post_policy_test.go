package s3

import (
	"encoding/base64"
	"errors"
	"net/http"
	"testing"
	"time"
)

const testPolicyBucket = "demo-bucket"

// policyDoc wraps a conditions array in a not-yet-expired policy document.
func policyDoc(conditions string) string {
	return `{"expiration":"2030-01-01T00:00:00Z","conditions":` + conditions + `}`
}

type policyCase struct {
	doc  string
	key  string // the object key after ${filename} expansion
	form map[string][]string
	size int64
	want string // the refusal message, empty if the upload is accepted
}

// policyCases has one accepted and refused upload for each rule of a POST
// policy.
func policyCases() map[string]policyCase {
	const failed = "Invalid according to Policy: Policy Condition failed: "

	startsWith := func(field, prefix string) string {
		return policyDoc(`[["starts-with","$` + field + `","` + prefix + `"]]`)
	}
	form := func(field, value string) map[string][]string { return map[string][]string{field: {value}} }

	return map[string]policyCase{
		"eq as an object":            {doc: policyDoc(`[{"acl":"private"}]`), form: form("acl", "public-read"), want: failed + `["eq", "$acl", "private"]`},
		"eq as an array":             {doc: policyDoc(`[["eq","$acl","private"]]`), form: form("acl", "private")},
		"starts-with":                {doc: startsWith("key", "a/"), key: "b/x", form: form("key", "b/x"), want: failed + `["starts-with", "$key", "a/"]`},
		"empty prefix, absent field": {doc: startsWith("success_action_redirect", "")},
		"starts-with on metadata":    {doc: startsWith("x-amz-meta-tags", "a,"), form: form("x-amz-meta-tags", "a,b")},
		"starts-with on the bucket":  {doc: startsWith("bucket", "demo"), want: failed + `["starts-with", "$bucket", "demo"]`},
		"every content type matches": {doc: startsWith(contentTypeHeader, "image/"), form: form(contentTypeHeader, "image/png,image/gif")},
		"one content type differs":   {doc: startsWith(contentTypeHeader, "image/"), form: form(contentTypeHeader, "image/png,text/plain"), want: failed + `["starts-with", "$Content-Type", "image/"]`},
		"field names ignore case":    {doc: policyDoc(`[{"x-amz-meta-owner":"eric"}]`), form: form("X-Amz-Meta-Owner", "eric")},
		"bucket of the request":      {doc: policyDoc(`[{"bucket":"other"}]`), want: failed + `["eq", "$bucket", "other"]`},
		"key after expansion":        {doc: startsWith("key", "u/photo"), key: "u/photo.jpg", form: form("key", "u/${filename}")},
		"size at the minimum":        {doc: policyDoc(`[["content-length-range",10,20]]`), size: 10},
		"size at the maximum":        {doc: policyDoc(`[["content-length-range",10,20]]`), size: 20},
		"size below the minimum":     {doc: policyDoc(`[["content-length-range",10,20]]`), size: 9, want: "Your proposed upload is smaller than the minimum allowed size"},
		"size above a zero maximum":  {doc: policyDoc(`[["content-length-range",0,0]]`), size: 1, want: "Your proposed upload exceeds the maximum allowed size"},
		"size above the maximum":     {doc: policyDoc(`[["content-length-range",10,20]]`), size: 21, want: "Your proposed upload exceeds the maximum allowed size"},
		"range that is not a number": {doc: policyDoc(`[["content-length-range","1","10"]]`), want: failed + `["content-length-range", "1", "10"]`},
		"field without a dollar":     {doc: policyDoc(`[["eq","acl","private"]]`), form: form("acl", "private"), want: failed + `["eq", "acl", "private"]`},
		"unknown operator":           {doc: policyDoc(`[["contains","$acl","p"]]`), form: form("acl", "private"), want: failed + `["contains", "$acl", "p"]`},
		"value that is not a string": {doc: policyDoc(`[{"acl":1}]`), form: form("acl", "1"), want: failed + `["eq", "$acl", 1]`},
		"fields with no condition":   {doc: policyDoc(`[]`), form: map[string][]string{"zeta": {"1"}, "alpha": {"2"}}, want: "Invalid according to Policy: Extra input fields: alpha, zeta"},
		"fields that need none":      {doc: policyDoc(`[]`), form: map[string][]string{"policy": {"p"}, "x-amz-signature": {"s"}, "file": {"f"}, "x-ignore-me": {"1"}}},
		"expired":                    {doc: `{"expiration":"2020-01-01T00:00:00.000Z","conditions":[]}`, want: "Invalid according to Policy: Policy expired."},
	}
}

func TestPostPolicy_Evaluate(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

	for name, tc := range policyCases() {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			policy, err := parsePostPolicy(base64.StdEncoding.EncodeToString([]byte(tc.doc)))
			if err != nil {
				t.Fatalf("parsePostPolicy(%s): %v", tc.doc, err)
			}

			err = policy.evaluate(testPolicyBucket, tc.key, tc.form, tc.size, now)

			var refused *postPolicyError

			switch {
			case tc.want == "" && err != nil:
				t.Errorf("refused: %v", err)
			case tc.want != "" && (!errors.As(err, &refused) || refused.Message != tc.want):
				t.Errorf("got %v, want %q", err, tc.want)
			}
		})
	}
}

func TestParsePostPolicy_RejectsMalformedDocuments(t *testing.T) {
	t.Parallel()

	encode := func(doc string) string { return base64.StdEncoding.EncodeToString([]byte(doc)) }

	for encoded, message := range map[string]string{
		"%%%not-base64%%%":          "The content of the form does not meet the conditions specified in the policy document.",
		encode("{oops"):             "Invalid Policy: Invalid JSON.",
		encode(`{"conditions":[]}`): "Invalid Policy: Missing expiration.",
		encode(`{"expiration":"tomorrow","conditions":[]}`): "Invalid Policy: Invalid expiration.",
		encode(`{"expiration":"2030-01-01T00:00:00Z"}`):     "Invalid Policy: Missing conditions.",
		encode(policyDoc(`[{"acl":"private","key":"a"}]`)):  "Invalid Policy: Invalid Simple-Condition: Simple-Conditions must have exactly one property specified.",
	} {
		_, err := parsePostPolicy(encoded)

		var refused *postPolicyError
		if !errors.As(err, &refused) || refused.Status != http.StatusBadRequest ||
			refused.Code != "InvalidPolicyDocument" || refused.Message != message {
			t.Errorf("parsePostPolicy(%q) = %v, want %q", encoded, err, message)
		}
	}
}
