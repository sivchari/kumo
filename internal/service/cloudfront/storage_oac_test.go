package cloudfront

import (
	"context"
	"errors"
	"testing"
)

const (
	oacTestS3Domain     = "mybucket.s3.us-east-1.amazonaws.com"
	oacTestLambdaDomain = "abc123.lambda-url.us-east-1.on.aws"
	oacTestPlainDomain  = "example.com"
)

func validOAC(name, originType string) *OriginAccessControlConfig {
	return &OriginAccessControlConfig{Name: name, SigningProtocol: oacSigningProtocolSigV4, SigningBehavior: oacSigningAlways, OriginAccessControlOriginType: originType}
}

func errorCode(t *testing.T, err error) string {
	t.Helper()

	var cfErr *Error
	if !errors.As(err, &cfErr) {
		t.Fatalf("expected a CloudFront error, got %v", err)
	}

	return cfErr.Code
}

func TestValidateOriginAccessControlConfig(t *testing.T) {
	t.Parallel()

	cases := map[string]*OriginAccessControlConfig{
		"empty name":      {SigningProtocol: oacSigningProtocolSigV4, SigningBehavior: oacSigningAlways, OriginAccessControlOriginType: oacOriginTypeS3},
		"long name":       validOAC(string(make([]byte, oacNameMaxLength+1)), oacOriginTypeS3),
		"bad origin type": validOAC("n", "ec2"),
		"bad behavior":    {Name: "n", SigningProtocol: oacSigningProtocolSigV4, SigningBehavior: "sometimes", OriginAccessControlOriginType: oacOriginTypeS3},
		"bad protocol":    {Name: "n", SigningProtocol: "sigv2", SigningBehavior: oacSigningAlways, OriginAccessControlOriginType: oacOriginTypeS3},
	}

	for name, cfg := range cases {
		if err := validateOriginAccessControlConfig(cfg); err == nil || errorCode(t, err) != errInvalidArgument {
			t.Errorf("%s: err = %v, want InvalidArgument", name, err)
		}
	}

	for _, originType := range []string{oacOriginTypeS3, oacOriginTypeLambda, oacOriginTypeMediaStore, oacOriginTypeMediaPackageV2} {
		if err := validateOriginAccessControlConfig(validOAC("n", originType)); err != nil {
			t.Errorf("%s: unexpected error %v", originType, err)
		}
	}
}

// TestOriginDomainSupportsOAC — which origin domains an origin access control
// of each type can be attached to.
func TestOriginDomainSupportsOAC(t *testing.T) {
	t.Parallel()

	cases := []struct {
		originType, domain string
		want               bool
	}{
		{oacOriginTypeS3, "mybucket.s3-us-west-2.amazonaws.com", true},
		{oacOriginTypeS3, "my-ap-123456789012.s3-accesspoint.us-east-1.amazonaws.com", true},
		{oacOriginTypeS3, "mfzwi23gnjvgw.mrap.accesspoint.s3-global.amazonaws.com", true},
		{oacOriginTypeS3, "mybucket.s3.cn-north-1.amazonaws.com.cn", true},
		{oacOriginTypeS3, "mybucket.s3-website.ap-northeast-1.amazonaws.com", false},
		{oacOriginTypeS3, "mybucket.s3-accelerate.amazonaws.com", false},
		{oacOriginTypeLambda, testLambdaURLLocal, true},
		{oacOriginTypeLambda, "app.lambda-url.example.com", false},
		{oacOriginTypeMediaStore, oacTestPlainDomain, true},
	}

	for _, tc := range cases {
		if got := originDomainSupportsOAC(tc.originType, tc.domain); got != tc.want {
			t.Errorf("originDomainSupportsOAC(%q, %q) = %v, want %v", tc.originType, tc.domain, got, tc.want)
		}
	}
}

func TestListOriginAccessControls_Pagination(t *testing.T) {
	t.Parallel()

	store := NewMemoryStorage()
	ctx := context.Background()

	for _, name := range []string{"a", "b", "c"} {
		if _, err := store.CreateOriginAccessControl(ctx, validOAC(name, oacOriginTypeS3)); err != nil {
			t.Fatalf("CreateOriginAccessControl(%s): %v", name, err)
		}
	}

	first, next, err := store.ListOriginAccessControls(ctx, "", 2)
	if err != nil || len(first) != 2 || next != first[1].ID || first[0].ID >= first[1].ID {
		t.Fatalf("first page = %d items, next %q, err %v", len(first), next, err)
	}

	second, next, err := store.ListOriginAccessControls(ctx, next, 2)
	if err != nil || len(second) != 1 || next != "" || second[0].ID <= first[1].ID {
		t.Fatalf("second page = %d items, next %q, err %v", len(second), next, err)
	}

	// A non-positive page size falls back to the default instead of panicking.
	defaulted, next, err := store.ListOriginAccessControls(ctx, "", 0)
	if err != nil || len(defaulted) != 3 || next != "" {
		t.Fatalf("maxItems 0 = %d items, next %q, err %v", len(defaulted), next, err)
	}
}
