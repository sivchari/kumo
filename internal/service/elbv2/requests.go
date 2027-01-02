package elbv2

import (
	"cmp"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
)

// maxTargetGroupWeight is the greatest weight of a target group in a forward
// action.
const maxTargetGroupWeight = 999

// resourceName is the form of a load balancer or target group name: up to 32
// letters, digits and hyphens, no hyphen first or last.
var resourceName = regexp.MustCompile(`^[a-zA-Z0-9]([a-zA-Z0-9-]{0,30}[a-zA-Z0-9])?$`)

func checkName(name string) error {
	if !resourceName.MatchString(name) {
		return &Error{
			Code:    errValidation,
			Message: "The name '" + name + "' must be 1 to 32 letters, digits or hyphens, and not begin or end with a hyphen",
		}
	}

	return nil
}

// newTags returns the Tags of a request that creates a resource. It fails
// before anything is created when they cannot be attached.
func newTags(form url.Values) (map[string]string, error) {
	tags := tagList(form)

	if key, dup := duplicateTagKey(tags); dup {
		return nil, &Error{Code: errDuplicateTagKeys, Message: "Duplicate tag key '" + key + "'"}
	}

	if len(tags) > maxTagsPerResource {
		return nil, &Error{Code: errTooManyTags, Message: fmt.Sprintf("Cannot exceed %d tags per resource", maxTagsPerResource)}
	}

	return tagMap(tags), nil
}

func createLoadBalancerRequest(form url.Values) (*CreateLoadBalancerRequest, error) {
	name := form.Get("Name")
	if strings.HasPrefix(name, "internal-") {
		return nil, &Error{Code: errValidation, Message: "A load balancer name cannot begin with 'internal-'"}
	}

	tags, tagErr := newTags(form)
	if err := errors.Join(checkName(name), tagErr); err != nil {
		return nil, err
	}

	subnets, mappings, err := requestedSubnets(form)
	if err != nil {
		return nil, err
	}

	return &CreateLoadBalancerRequest{
		Name:                         name,
		Subnets:                      subnets,
		SubnetMappings:               mappings,
		SecurityGroups:               stringList(form, "SecurityGroups"),
		Scheme:                       form.Get("Scheme"),
		Type:                         form.Get("Type"),
		IPAddressType:                form.Get("IpAddressType"),
		EnablePrefixForIpv6SourceNat: form.Get("EnablePrefixForIpv6SourceNat"),
		Tags:                         tags,
	}, nil
}

// requestedSubnets returns the IDs of the subnets that a request names, by
// Subnets or by SubnetMappings, and the mappings.
func requestedSubnets(form url.Values) ([]string, []SubnetMapping, error) {
	subnets := stringList(form, "Subnets")
	mappings := subnetMappings(form)

	if len(subnets) > 0 && len(mappings) > 0 {
		return nil, nil, &Error{Code: errValidation, Message: "Specify either Subnets or SubnetMappings"}
	}

	for i := range mappings {
		subnets = append(subnets, mappings[i].SubnetID)
	}

	return subnets, mappings, nil
}

func subnetMappings(form url.Values) []SubnetMapping {
	members := memberList(form, "SubnetMappings")
	mappings := make([]SubnetMapping, 0, len(members))

	for _, member := range members {
		mappings = append(mappings, SubnetMapping{
			SubnetID: member.Get("SubnetId"),
			Address: LoadBalancerAddress{
				AllocationID:       member.Get("AllocationId"),
				PrivateIPv4Address: member.Get("PrivateIPv4Address"),
				IPv6Address:        member.Get("IPv6Address"),
			},
			SourceNatIpv6Prefix: member.Get("SourceNatIpv6Prefix"),
		})
	}

	return mappings
}

func createTargetGroupRequest(form url.Values) (*CreateTargetGroupRequest, error) {
	port, portErr := intMember(form, "Port")
	enabled, enabledErr := boolMember(form, "HealthCheckEnabled")
	interval, intervalErr := intMember(form, "HealthCheckIntervalSeconds")
	timeout, timeoutErr := intMember(form, "HealthCheckTimeoutSeconds")
	healthy, healthyErr := intMember(form, "HealthyThresholdCount")
	unhealthy, unhealthyErr := intMember(form, "UnhealthyThresholdCount")

	tags, tagErr := newTags(form)

	err := errors.Join(checkName(form.Get("Name")), portErr, enabledErr, intervalErr, timeoutErr,
		healthyErr, unhealthyErr, tagErr)
	if err != nil {
		return nil, err
	}

	req := &CreateTargetGroupRequest{
		Name:                       form.Get("Name"),
		Protocol:                   form.Get("Protocol"),
		Port:                       port,
		VpcID:                      form.Get("VpcId"),
		HealthCheckProtocol:        form.Get("HealthCheckProtocol"),
		HealthCheckPort:            form.Get("HealthCheckPort"),
		HealthCheckEnabled:         enabled,
		HealthCheckPath:            form.Get("HealthCheckPath"),
		HealthCheckIntervalSeconds: interval,
		HealthCheckTimeoutSeconds:  timeout,
		HealthyThresholdCount:      healthy,
		UnhealthyThresholdCount:    unhealthy,
		TargetType:                 form.Get("TargetType"),
		Tags:                       tags,
		ProtocolVersion:            form.Get("ProtocolVersion"),
		IPAddressType:              form.Get("IpAddressType"),
	}

	if matcher := structMembers(form, "Matcher"); matcher != nil {
		req.Matcher = &Matcher{HTTPCode: matcher.Get("HttpCode"), GrpcCode: matcher.Get("GrpcCode")}
	}

	return req, nil
}

func createListenerRequest(form url.Values) (*CreateListenerRequest, error) {
	port, portErr := intMember(form, "Port")
	actions, actionsErr := actionList(form, "DefaultActions")
	security, securityErr := listenerSecurity(form)
	tags, tagErr := newTags(form)

	if err := errors.Join(portErr, actionsErr, securityErr, tagErr); err != nil {
		return nil, err
	}

	if len(actions) == 0 {
		return nil, &Error{Code: errValidation, Message: "DefaultActions is required"}
	}

	return &CreateListenerRequest{
		LoadBalancerArn:  form.Get("LoadBalancerArn"),
		Protocol:         form.Get("Protocol"),
		Port:             port,
		DefaultActions:   actions,
		Tags:             tags,
		ListenerSecurity: security,
	}, nil
}

// listenerSecurity returns the TLS settings that the request gives.
func listenerSecurity(form url.Values) (ListenerSecurity, error) {
	security := ListenerSecurity{SslPolicy: form.Get("SslPolicy")}

	for _, member := range memberList(form, "Certificates") {
		security.Certificates = append(security.Certificates, Certificate{CertificateArn: member.Get("CertificateArn")})
	}

	if policies := stringList(form, "AlpnPolicy"); len(policies) > 0 {
		security.AlpnPolicy = policies
	}

	mutual := structMembers(form, "MutualAuthentication")
	if mutual == nil {
		return security, nil
	}

	ignoreExpiry, err := boolMember(mutual, "IgnoreClientCertificateExpiry")
	security.MutualAuthentication = &MutualAuthentication{
		Mode:                          mutual.Get("Mode"),
		TrustStoreArn:                 mutual.Get("TrustStoreArn"),
		IgnoreClientCertificateExpiry: ignoreExpiry,
		AdvertiseTrustStoreCaNames:    mutual.Get("AdvertiseTrustStoreCaNames"),
	}

	return security, err
}

// actionList returns the actions of the list name, and nil when there are none.
func actionList(form url.Values, name string) ([]Action, error) {
	var actions []Action

	for _, member := range memberList(form, name) {
		order, err := intMember(member, "Order")
		if err != nil {
			return nil, err
		}

		action := Action{
			Type:           member.Get("Type"),
			TargetGroupArn: member.Get(fieldTargetGroupArn),
			Order:          order,
		}

		if err := actionConfigs(member, &action); err != nil {
			return nil, err
		}

		actions = append(actions, action)
	}

	return actions, nil
}

// actionConfigs sets on action the configurations that the request gives, with
// the defaults of what they leave out.
func actionConfigs(form url.Values, action *Action) error {
	if forward := structMembers(form, "ForwardConfig"); forward != nil {
		cfg, err := forwardConfig(forward)
		if err != nil {
			return err
		}

		action.ForwardConfig = cfg
	}

	if redirect := structMembers(form, "RedirectConfig"); redirect != nil {
		action.RedirectConfig = &RedirectActionConfig{
			Protocol:   cmp.Or(redirect.Get("Protocol"), "#{protocol}"),
			Port:       cmp.Or(redirect.Get("Port"), "#{port}"),
			Host:       cmp.Or(redirect.Get("Host"), "#{host}"),
			Path:       cmp.Or(redirect.Get("Path"), "/#{path}"),
			Query:      cmp.Or(redirect.Get("Query"), "#{query}"),
			StatusCode: redirect.Get("StatusCode"),
		}
	}

	if fixed := structMembers(form, "FixedResponseConfig"); fixed != nil {
		action.FixedResponseConfig = &FixedResponseActionConfig{
			StatusCode:  fixed.Get("StatusCode"),
			ContentType: fixed.Get("ContentType"),
			MessageBody: fixed.Get("MessageBody"),
		}
	}

	if jwt := structMembers(form, "JwtValidationConfig"); jwt != nil {
		action.JwtValidationConfig = jwtValidationConfig(jwt)
	}

	return authenticateConfigs(form, action)
}

func authenticateConfigs(form url.Values, action *Action) error {
	if oidc := structMembers(form, "AuthenticateOidcConfig"); oidc != nil {
		timeout, err := sessionTimeout(oidc)
		if err != nil {
			return err
		}

		action.AuthenticateOidcConfig = &AuthenticateOidcActionConfig{
			Issuer:                           oidc.Get("Issuer"),
			AuthorizationEndpoint:            oidc.Get("AuthorizationEndpoint"),
			TokenEndpoint:                    oidc.Get("TokenEndpoint"),
			UserInfoEndpoint:                 oidc.Get("UserInfoEndpoint"),
			ClientID:                         oidc.Get("ClientId"),
			AuthenticationRequestExtraParams: stringMap(oidc, "AuthenticationRequestExtraParams"),
			OnUnauthenticatedRequest:         cmp.Or(oidc.Get("OnUnauthenticatedRequest"), defaultOnUnauthenticated),
			Scope:                            cmp.Or(oidc.Get("Scope"), defaultScope),
			SessionCookieName:                cmp.Or(oidc.Get("SessionCookieName"), defaultSessionCookie),
			SessionTimeout:                   timeout,
		}
	}

	if cognito := structMembers(form, "AuthenticateCognitoConfig"); cognito != nil {
		timeout, err := sessionTimeout(cognito)
		if err != nil {
			return err
		}

		action.AuthenticateCognitoConfig = &AuthenticateCognitoActionConfig{
			UserPoolArn:                      cognito.Get("UserPoolArn"),
			UserPoolClientID:                 cognito.Get("UserPoolClientId"),
			UserPoolDomain:                   cognito.Get("UserPoolDomain"),
			AuthenticationRequestExtraParams: stringMap(cognito, "AuthenticationRequestExtraParams"),
			OnUnauthenticatedRequest:         cmp.Or(cognito.Get("OnUnauthenticatedRequest"), defaultOnUnauthenticated),
			Scope:                            cmp.Or(cognito.Get("Scope"), defaultScope),
			SessionCookieName:                cmp.Or(cognito.Get("SessionCookieName"), defaultSessionCookie),
			SessionTimeout:                   timeout,
		}
	}

	return nil
}

// Defaults of the authentication actions.
const (
	defaultOnUnauthenticated = "authenticate"
	defaultScope             = "openid"
	defaultSessionCookie     = "AWSELBAuthSessionCookie"
	defaultSessionTimeout    = 604800
)

func sessionTimeout(form url.Values) (int, error) {
	timeout, err := intMember(form, "SessionTimeout")

	return cmp.Or(timeout, defaultSessionTimeout), err
}

func jwtValidationConfig(form url.Values) *JwtValidationActionConfig {
	cfg := &JwtValidationActionConfig{Issuer: form.Get("Issuer"), JwksEndpoint: form.Get("JwksEndpoint")}

	for _, member := range memberList(form, "AdditionalClaims") {
		cfg.AdditionalClaims = append(cfg.AdditionalClaims, JwtClaim{
			Format: member.Get("Format"),
			Name:   member.Get("Name"),
			Values: stringList(member, "Values"),
		})
	}

	return cfg
}

func forwardConfig(form url.Values) (*ForwardActionConfig, error) {
	cfg := &ForwardActionConfig{}

	for _, member := range memberList(form, "TargetGroups") {
		weight, err := intMember(member, "Weight")
		if err != nil {
			return nil, err
		}

		if weight < 0 || weight > maxTargetGroupWeight {
			return nil, &Error{
				Code:    errValidation,
				Message: fmt.Sprintf("Weight must be from 0 to %d", maxTargetGroupWeight),
			}
		}

		cfg.TargetGroups = append(cfg.TargetGroups,
			TargetGroupTuple{TargetGroupArn: member.Get(fieldTargetGroupArn), Weight: weight})
	}

	if stickiness := structMembers(form, "TargetGroupStickinessConfig"); stickiness != nil {
		duration, err := intMember(stickiness, "DurationSeconds")
		if err != nil {
			return nil, err
		}

		cfg.StickinessConfig = &TargetGroupStickinessConfig{
			Enabled:         stickiness.Get("Enabled") == attrValueTrue,
			DurationSeconds: duration,
		}
	}

	return cfg, nil
}

// conditionList returns the conditions of the Conditions list, each with the
// values of either its Values or its typed configuration.
func conditionList(form url.Values) []RuleCondition {
	members := memberList(form, "Conditions")
	// nil, not empty, when there are none: ModifyRule keeps the stored ones.
	if len(members) == 0 {
		return nil
	}

	conditions := make([]RuleCondition, 0, len(members))

	for _, member := range members {
		conditions = append(conditions, ruleCondition(member))
	}

	return conditions
}

func ruleCondition(form url.Values) RuleCondition {
	condition := RuleCondition{Field: form.Get("Field"), Values: stringList(form, "Values")}

	for _, name := range conditionConfigs {
		config := structMembers(form, name)
		if values := stringList(config, "Values"); len(values) > 0 {
			condition.Values = values
		}

		if regex := stringList(config, "RegexValues"); len(regex) > 0 {
			condition.RegexValues = regex
		}
	}

	condition.HTTPHeaderName = form.Get("HttpHeaderConfig.HttpHeaderName")

	for _, pair := range memberList(structMembers(form, "QueryStringConfig"), "Values") {
		condition.QueryStrings = append(condition.QueryStrings,
			QueryStringPair{Key: pair.Get("Key"), Value: pair.Get("Value")})
	}

	return condition
}

// conditionConfigs names the typed configurations that hold a list of values.
var conditionConfigs = []string{
	"HostHeaderConfig", "PathPatternConfig", "HttpHeaderConfig", "HttpRequestMethodConfig", "SourceIpConfig",
}

func targetList(form url.Values) ([]Target, error) {
	var targets []Target

	for _, member := range memberList(form, "Targets") {
		port, err := intMember(member, "Port")
		if err != nil {
			return nil, err
		}

		targets = append(targets, Target{
			ID:               member.Get("Id"),
			Port:             port,
			AvailabilityZone: member.Get("AvailabilityZone"),
		})
	}

	return targets, nil
}

// rulePriorities returns the priority asked for each rule ARN.
func rulePriorities(form url.Values) map[string]string {
	out := map[string]string{}

	for _, member := range memberList(form, "RulePriorities") {
		if arn := member.Get("RuleArn"); arn != "" {
			out[arn] = member.Get("Priority")
		}
	}

	return out
}

// tagList returns the Tags list, skipping entries without a key.
func tagList(form url.Values) []tagPair {
	var tags []tagPair

	for _, member := range memberList(form, "Tags") {
		if key := member.Get("Key"); key != "" {
			tags = append(tags, tagPair{Key: key, Value: member.Get("Value")})
		}
	}

	return tags
}

func tagMap(tags []tagPair) map[string]string {
	out := make(map[string]string, len(tags))

	for _, tag := range tags {
		out[tag.Key] = tag.Value
	}

	return out
}

// attributeMap returns the Attributes list as a map.
func attributeMap(form url.Values) map[string]string {
	out := map[string]string{}

	for _, member := range memberList(form, "Attributes") {
		if key := member.Get("Key"); key != "" {
			out[key] = member.Get("Value")
		}
	}

	return out
}
