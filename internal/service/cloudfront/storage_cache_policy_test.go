package cloudfront

import (
	"context"
	"strings"
	"testing"
)

const cachePolicyTestHeader = "Origin"

func validCachePolicy(name string) *CachePolicyConfig {
	return &CachePolicyConfig{
		Name:       name,
		DefaultTTL: new(int64(60)),
		MaxTTL:     new(int64(120)),
		MinTTL:     new(int64(0)),
		Parameters: &CachePolicyParameters{
			EnableAcceptEncodingGzip: new(false),
			HeadersConfig:            &CachePolicyHeadersConfig{HeaderBehavior: cachePolicyBehaviorWhitelist, Headers: &CachePolicyNames{Quantity: new(1), Items: &CachePolicyNameItems{Name: []string{cachePolicyTestHeader}}}},
			CookiesConfig:            &CachePolicyCookiesConfig{CookieBehavior: cachePolicyBehaviorNone},
			QueryStringsConfig:       &CachePolicyQueryStrings{QueryStringBehavior: cachePolicyBehaviorAll},
		},
	}
}

func TestValidateCachePolicyConfig(t *testing.T) {
	t.Parallel()

	mutate := func(f func(*CachePolicyConfig)) *CachePolicyConfig {
		cfg := validCachePolicy("n")
		f(cfg)

		return cfg
	}

	cases := map[string]struct {
		cfg  *CachePolicyConfig
		want string
	}{
		"empty name":        {mutate(func(c *CachePolicyConfig) { c.Name = "" }), errInvalidArgument},
		"missing MinTTL":    {mutate(func(c *CachePolicyConfig) { c.MinTTL = nil }), errInvalidArgument},
		"long comment":      {mutate(func(c *CachePolicyConfig) { c.Comment = strings.Repeat("あ", cachePolicyCommentMaxLength+1) }), errInvalidArgument},
		"missing gzip":      {mutate(func(c *CachePolicyConfig) { c.Parameters.EnableAcceptEncodingGzip = nil }), errInvalidArgument},
		"missing headers":   {mutate(func(c *CachePolicyConfig) { c.Parameters.HeadersConfig = nil }), errInvalidArgument},
		"bad header mode":   {mutate(func(c *CachePolicyConfig) { c.Parameters.HeadersConfig.HeaderBehavior = cachePolicyBehaviorAll }), errInvalidArgument},
		"bad cookie mode":   {mutate(func(c *CachePolicyConfig) { c.Parameters.CookiesConfig.CookieBehavior = "some" }), errInvalidArgument},
		"bad query mode":    {mutate(func(c *CachePolicyConfig) { c.Parameters.QueryStringsConfig.QueryStringBehavior = "some" }), errInvalidArgument},
		"missing quantity":  {mutate(func(c *CachePolicyConfig) { c.Parameters.HeadersConfig.Headers.Quantity = nil }), errInvalidArgument},
		"quantity mismatch": {mutate(func(c *CachePolicyConfig) { c.Parameters.HeadersConfig.Headers.Quantity = new(2) }), errInconsistentQuantities},
	}

	for name, tc := range cases {
		if err := validateCachePolicyConfig(tc.cfg); err == nil || errorCode(t, err) != tc.want {
			t.Errorf("%s: err = %v, want %s", name, err, tc.want)
		}
	}

	// The comment limit counts characters, not bytes, and the cache key
	// parameters are optional.
	longest := mutate(func(c *CachePolicyConfig) { c.Comment = strings.Repeat("あ", cachePolicyCommentMaxLength) })
	for _, cfg := range []*CachePolicyConfig{longest, {Name: "n", MinTTL: new(int64(0))}} {
		if err := validateCachePolicyConfig(cfg); err != nil {
			t.Errorf("valid config rejected: %v", err)
		}
	}
}

func TestNormalizeCachePolicyConfig_Defaults(t *testing.T) {
	t.Parallel()

	cases := []struct {
		min                  int64
		def                  *int64 // nil when DefaultTTL is omitted
		wantDefault, wantMax int64
	}{
		{0, nil, cachePolicyDefaultTTL, cachePolicyDefaultMaxTTL},
		{100000, nil, 100000, cachePolicyDefaultMaxTTL},
		{40000000, nil, 40000000, 40000000},
		// MaxTTL defaults to DefaultTTL when MinTTL or DefaultTTL is more
		// than one year, even when that DefaultTTL is the smaller one.
		{0, new(int64(40000000)), 40000000, 40000000},
		{40000000, new(int64(100)), 100, 100},
	}

	for _, tc := range cases {
		got, err := normalizeCachePolicyConfig(&CachePolicyConfig{Name: "n", MinTTL: new(tc.min), DefaultTTL: tc.def})
		if err != nil {
			t.Fatalf("normalize: %v", err)
		}

		if *got.DefaultTTL != tc.wantDefault || *got.MaxTTL != tc.wantMax {
			t.Errorf("MinTTL %d (DefaultTTL omitted: %v): DefaultTTL %d MaxTTL %d, want %d %d", tc.min, tc.def == nil, *got.DefaultTTL, *got.MaxTTL, tc.wantDefault, tc.wantMax)
		}
	}

	explicit, err := normalizeCachePolicyConfig(&CachePolicyConfig{Name: "n", MinTTL: new(int64(0)), DefaultTTL: new(int64(0)), MaxTTL: new(int64(0))})
	if err != nil || *explicit.DefaultTTL != 0 || *explicit.MaxTTL != 0 {
		t.Errorf("explicit zero TTLs must be kept: %+v, %v", explicit, err)
	}
}

func TestCachePolicy_StoredStateIsIsolated(t *testing.T) {
	t.Parallel()

	store := NewMemoryStorage()
	ctx := context.Background()

	cfg := validCachePolicy("isolated")

	created, err := store.CreateCachePolicy(ctx, cfg)
	if err != nil {
		t.Fatalf("CreateCachePolicy: %v", err)
	}

	cfg.Parameters.HeadersConfig.Headers.Items.Name[0] = "mutated-request"
	*cfg.MinTTL = 99
	created.Config.Parameters.HeadersConfig.Headers.Items.Name[0] = "mutated-result"
	*created.Config.Parameters.EnableAcceptEncodingGzip = true

	got, err := store.GetCachePolicy(ctx, created.ID)
	if err != nil {
		t.Fatalf("GetCachePolicy: %v", err)
	}

	if got.Config.Parameters.HeadersConfig.Headers.Items.Name[0] != cachePolicyTestHeader || *got.Config.MinTTL != 0 || *got.Config.Parameters.EnableAcceptEncodingGzip {
		t.Errorf("stored policy was mutated through a caller's pointer: %+v", got.Config.Parameters)
	}
}
