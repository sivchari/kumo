package cloudfront

import "testing"

const (
	originJPG  = "jpg"
	apiPattern = "/api/*"
	jpgPattern = "images/*.jpg"
)

// TestMatchPathPattern covers the wildcard rules from the CloudFront
// developer guide: `*` is zero or more characters (across `/`), `?` exactly
// one, matching is case-sensitive and a leading `/` is implied.
func TestMatchPathPattern(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		pattern, path string
		want          bool
	}{
		{jpgPattern, "images/product1/sample.jpg", true},
		{jpgPattern, "images/sample.gif", false},
		{"/images/*.jpg", "images/sample.jpg", true},
		{apiPattern, "api/", true},
		{apiPattern, "api", false},
		{"a*b*c", "axbxbxc", true},
		{"a?b", "aéb", true},
		{"a?b", "aééb", false},
		{"*.doc?", "report.doc", false},
		{"*.jpg", "LOGO.JPG", false},
		{"exact.txt", "exact.txt.bak", false},
	} {
		if got := matchPathPattern(tc.pattern, tc.path); got != tc.want {
			t.Errorf("matchPathPattern(%q, %q) = %v, want %v", tc.pattern, tc.path, got, tc.want)
		}
	}
}

// TestResolveBehavior — ordered behaviours win in list order and the default
// behaviour is the fallback.
func TestResolveBehavior(t *testing.T) {
	t.Parallel()

	dist := &Distribution{DistributionConfig: &DistributionConfig{
		DefaultCacheBehavior: &DefaultCacheBehavior{TargetOriginID: originDefault},
		CacheBehaviors: &CacheBehaviors{Quantity: 2, Items: []CacheBehavior{
			{PathPattern: jpgPattern, DefaultCacheBehavior: DefaultCacheBehavior{TargetOriginID: originJPG}},
			{PathPattern: "images/*", DefaultCacheBehavior: DefaultCacheBehavior{TargetOriginID: "images"}},
		}},
	}}

	for path, want := range map[string]string{
		"images/a.jpg": originJPG,
		"images/a.gif": "images",
		"other/a.jpg":  originDefault,
	} {
		if got := resolveBehavior(dist, path); got == nil || got.TargetOriginID != want {
			t.Errorf("resolveBehavior(%q) = %+v, want target %q", path, got, want)
		}
	}
}
