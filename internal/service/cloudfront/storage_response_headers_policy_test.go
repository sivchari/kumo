package cloudfront

import (
	"context"
	"strings"
	"testing"
)

const responseHeadersPolicyTestHeader = "X-Kumo"

func validResponseHeadersPolicy(name string) *ResponseHeadersPolicyConfig {
	return &ResponseHeadersPolicyConfig{
		Name: name,
		CorsConfig: &ResponseHeadersPolicyCorsConfig{
			AccessControlAllowCredentials: new(false),
			AccessControlAllowHeaders:     &ResponseHeadersPolicyHeaderList{Quantity: new(1), Items: &ResponseHeadersPolicyHeaders{Header: []string{"*"}}},
			AccessControlAllowMethods:     &ResponseHeadersPolicyMethodList{Quantity: new(2), Items: &ResponseHeadersPolicyMethods{Method: []string{methodGet, methodHead}}},
			AccessControlAllowOrigins:     &ResponseHeadersPolicyOriginList{Quantity: new(1), Items: &ResponseHeadersPolicyOrigins{Origin: []string{"https://example.com"}}},
			AccessControlMaxAgeSec:        new(int32(0)),
			OriginOverride:                new(true),
		},
		CustomHeadersConfig: &ResponseHeadersPolicyCustomHeadersConfig{Quantity: new(1), Items: &ResponseHeadersPolicyCustomHeaderList{ResponseHeadersPolicyCustomHeader: []ResponseHeadersPolicyCustomHeader{
			{Header: new(responseHeadersPolicyTestHeader), Override: new(false), Value: new("1")},
		}}},
		SecurityHeadersConfig: &ResponseHeadersPolicySecurityHeadersConfig{
			FrameOptions:  &ResponseHeadersPolicyFrameOptions{FrameOption: "DENY", Override: new(true)},
			XSSProtection: &ResponseHeadersPolicyXSSProtection{Override: new(false), Protection: new(true), ModeBlock: new(false), ReportURI: new("https://example.com/report")},
		},
		ServerTimingHeadersConfig: &ResponseHeadersPolicyServerTimingHeadersConfig{Enabled: new(false), SamplingRate: new(12.3456)},
	}
}

// changedResponseHeadersPolicy returns a valid configuration changed by f.
func changedResponseHeadersPolicy(f func(*ResponseHeadersPolicyConfig)) *ResponseHeadersPolicyConfig {
	cfg := validResponseHeadersPolicy("n")
	f(cfg)

	return cfg
}

type invalidResponseHeadersPolicy struct {
	cfg  *ResponseHeadersPolicyConfig
	want string
}

// invalidResponseHeadersPolicies is one broken configuration per rule, with the
// error code each one gets.
func invalidResponseHeadersPolicies() map[string]invalidResponseHeadersPolicy {
	mutate := changedResponseHeadersPolicy

	return map[string]invalidResponseHeadersPolicy{
		"no name": {mutate(func(c *ResponseHeadersPolicyConfig) { c.Name = "" }), errInvalidArgument},
		"long comment": {mutate(func(c *ResponseHeadersPolicyConfig) {
			c.Comment = strings.Repeat("あ", responseHeadersPolicyCommentMaxLength+1)
		}), errInvalidArgument},
		"cors no credentials": {mutate(func(c *ResponseHeadersPolicyConfig) { c.CorsConfig.AccessControlAllowCredentials = nil }), errInvalidArgument},
		"cors no override":    {mutate(func(c *ResponseHeadersPolicyConfig) { c.CorsConfig.OriginOverride = nil }), errInvalidArgument},
		"cors no origins":     {mutate(func(c *ResponseHeadersPolicyConfig) { c.CorsConfig.AccessControlAllowOrigins = nil }), errInvalidArgument},
		"cors no items":       {mutate(func(c *ResponseHeadersPolicyConfig) { c.CorsConfig.AccessControlAllowHeaders.Items = nil }), errInvalidArgument},
		"bad method": {mutate(func(c *ResponseHeadersPolicyConfig) {
			c.CorsConfig.AccessControlAllowMethods.Items.Method[0] = "CONNECT"
		}), errInvalidArgument},
		"origin quantity": {mutate(func(c *ResponseHeadersPolicyConfig) { c.CorsConfig.AccessControlAllowOrigins.Quantity = new(3) }), errInconsistentQuantities},
		"method quantity": {mutate(func(c *ResponseHeadersPolicyConfig) { c.CorsConfig.AccessControlAllowMethods.Quantity = new(3) }), errInconsistentQuantities},
		"custom quantity": {mutate(func(c *ResponseHeadersPolicyConfig) { c.CustomHeadersConfig.Quantity = new(0) }), errInconsistentQuantities},
		"custom no value": {mutate(func(c *ResponseHeadersPolicyConfig) {
			c.CustomHeadersConfig.Items.ResponseHeadersPolicyCustomHeader[0].Value = nil
		}), errInvalidArgument},
		"remove no header": {mutate(func(c *ResponseHeadersPolicyConfig) {
			c.RemoveHeadersConfig = &ResponseHeadersPolicyRemoveHeadersConfig{Quantity: new(1), Items: &ResponseHeadersPolicyRemoveHeaderList{ResponseHeadersPolicyRemoveHeader: []ResponseHeadersPolicyRemoveHeader{{}}}}
		}), errInvalidArgument},
		"content type options no override": {mutate(func(c *ResponseHeadersPolicyConfig) {
			c.SecurityHeadersConfig.ContentTypeOptions = &ResponseHeadersPolicyContentTypeOptions{}
		}), errInvalidArgument},
		"bad frame option": {mutate(func(c *ResponseHeadersPolicyConfig) { c.SecurityHeadersConfig.FrameOptions.FrameOption = "ALLOW-FROM" }), errInvalidArgument},
		"bad referrer policy": {mutate(func(c *ResponseHeadersPolicyConfig) {
			c.SecurityHeadersConfig.ReferrerPolicy = &ResponseHeadersPolicyReferrerPolicy{Override: new(true), ReferrerPolicy: "never"}
		}), errInvalidArgument},
		"hsts no max age": {mutate(func(c *ResponseHeadersPolicyConfig) {
			c.SecurityHeadersConfig.StrictTransportSecurity = &ResponseHeadersPolicyStrictTransportSecurity{Override: new(true)}
		}), errInvalidArgument},
		"xss no protection":   {mutate(func(c *ResponseHeadersPolicyConfig) { c.SecurityHeadersConfig.XSSProtection.Protection = nil }), errInvalidArgument},
		"xss block reporting": {mutate(func(c *ResponseHeadersPolicyConfig) { c.SecurityHeadersConfig.XSSProtection.ModeBlock = new(true) }), errInvalidArgument},
		"timing no enabled":   {mutate(func(c *ResponseHeadersPolicyConfig) { c.ServerTimingHeadersConfig.Enabled = nil }), errInvalidArgument},
		"timing above 100":    {mutate(func(c *ResponseHeadersPolicyConfig) { c.ServerTimingHeadersConfig.SamplingRate = new(100.5) }), errInvalidArgument},
		"timing precision":    {mutate(func(c *ResponseHeadersPolicyConfig) { c.ServerTimingHeadersConfig.SamplingRate = new(0.12345) }), errInvalidArgument},
	}
}

func TestValidateResponseHeadersPolicyConfig(t *testing.T) {
	t.Parallel()

	for name, tc := range invalidResponseHeadersPolicies() {
		if err := validateResponseHeadersPolicyConfig(tc.cfg); err == nil || errorCode(t, err) != tc.want {
			t.Errorf("%s: err = %v, want %s", name, err, tc.want)
		}
	}

	// The limits are inclusive, and empty lists need no Items.
	atLimits := changedResponseHeadersPolicy(func(c *ResponseHeadersPolicyConfig) {
		c.Comment = strings.Repeat("あ", responseHeadersPolicyCommentMaxLength)
		c.ServerTimingHeadersConfig.SamplingRate = new(100.0)
		c.CustomHeadersConfig = &ResponseHeadersPolicyCustomHeadersConfig{Quantity: new(0)}
		c.RemoveHeadersConfig = &ResponseHeadersPolicyRemoveHeadersConfig{Quantity: new(0)}
	})
	if err := validateResponseHeadersPolicyConfig(atLimits); err != nil {
		t.Errorf("config at the limits rejected: %v", err)
	}
}

func TestResponseHeadersPolicy_StoredStateIsIsolated(t *testing.T) {
	t.Parallel()

	store := NewMemoryStorage()
	ctx := context.Background()

	cfg := validResponseHeadersPolicy("isolated")

	created, err := store.CreateResponseHeadersPolicy(ctx, cfg)
	if err != nil {
		t.Fatalf("CreateResponseHeadersPolicy: %v", err)
	}

	*cfg.CustomHeadersConfig.Items.ResponseHeadersPolicyCustomHeader[0].Header = "changed-request"
	cfg.CorsConfig.AccessControlAllowOrigins.Items.Origin[0] = "changed-request"
	*created.Config.SecurityHeadersConfig.FrameOptions.Override = false
	*created.Config.ServerTimingHeadersConfig.SamplingRate = 1

	got, err := store.GetResponseHeadersPolicy(ctx, created.ID)
	if err != nil {
		t.Fatalf("GetResponseHeadersPolicy: %v", err)
	}

	if *got.Config.CustomHeadersConfig.Items.ResponseHeadersPolicyCustomHeader[0].Header != responseHeadersPolicyTestHeader ||
		got.Config.CorsConfig.AccessControlAllowOrigins.Items.Origin[0] != "https://example.com" ||
		!*got.Config.SecurityHeadersConfig.FrameOptions.Override ||
		*got.Config.ServerTimingHeadersConfig.SamplingRate != 12.3456 {
		t.Errorf("stored policy was mutated through a caller's pointer: %+v", got.Config)
	}
}
