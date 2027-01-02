package elbv2

import (
	"encoding/xml"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"

	"github.com/google/uuid"
)

// fieldTargetGroupArn is the AWS Query form key for a single target
// group ARN; reused as both a top-level form field and an action /
// forward-config sub-field.
const fieldTargetGroupArn = "TargetGroupArn"

// Error codes for ELB.
const (
	errInvalidParameter = "InvalidParameterValue"
	errInternalError    = "InternalError"
	errInvalidAction    = "InvalidAction"
	errDuplicateTagKeys = "DuplicateTagKeys"
)

// requiredMember returns the value of key, and answers the request with an
// error when it has none.
func requiredMember(w http.ResponseWriter, r *http.Request, key string) (string, bool) {
	value := r.Form.Get(key)
	if value == "" {
		writeELBError(w, errInvalidParameter, key+" is required", http.StatusBadRequest)

		return "", false
	}

	return value, true
}

// CreateLoadBalancer handles the CreateLoadBalancer action.
func (s *Service) CreateLoadBalancer(w http.ResponseWriter, r *http.Request) {
	if _, ok := requiredMember(w, r, "Name"); !ok {
		return
	}

	req, err := createLoadBalancerRequest(r.Form)
	if err != nil {
		handleELBError(w, err)

		return
	}

	req.VpcID, req.Zones = s.placeSubnets(r.Context(), req.Subnets)

	lb, err := s.storage.CreateLoadBalancer(r.Context(), req)
	if err != nil {
		handleELBError(w, err)

		return
	}

	writeELBXMLResponse(w, XMLCreateLoadBalancerResponse{
		Xmlns: elbXMLNS,
		Result: XMLCreateLoadBalancerResult{
			LoadBalancers: XMLLoadBalancers{
				Members: []XMLLoadBalancer{convertToXMLLoadBalancer(lb)},
			},
		},
		ResponseMetadata: XMLResponseMetadata{RequestID: uuid.New().String()},
	})
}

// DeleteLoadBalancer handles the DeleteLoadBalancer action.
func (s *Service) DeleteLoadBalancer(w http.ResponseWriter, r *http.Request) {
	arn, ok := requiredMember(w, r, "LoadBalancerArn")
	if !ok {
		return
	}

	if err := s.storage.DeleteLoadBalancer(r.Context(), arn); err != nil {
		handleELBError(w, err)

		return
	}

	writeELBXMLResponse(w, XMLDeleteLoadBalancerResponse{
		Xmlns:            elbXMLNS,
		Result:           XMLDeleteLoadBalancerResult{},
		ResponseMetadata: XMLResponseMetadata{RequestID: uuid.New().String()},
	})
}

// DescribeLoadBalancers handles the DescribeLoadBalancers action.
func (s *Service) DescribeLoadBalancers(w http.ResponseWriter, r *http.Request) {
	lbs, next, err := s.loadBalancerPage(r.Context(), r.Form)
	if err != nil {
		handleELBError(w, err)

		return
	}

	xmlLbs := make([]XMLLoadBalancer, 0, len(lbs))
	for _, lb := range lbs {
		xmlLbs = append(xmlLbs, convertToXMLLoadBalancer(lb))
	}

	writeELBXMLResponse(w, XMLDescribeLoadBalancersResponse{
		Xmlns: elbXMLNS,
		Result: XMLDescribeLoadBalancersResult{
			LoadBalancers: XMLLoadBalancers{Members: xmlLbs},
			NextMarker:    next,
		},
		ResponseMetadata: XMLResponseMetadata{RequestID: uuid.New().String()},
	})
}

// CreateTargetGroup handles the CreateTargetGroup action.
func (s *Service) CreateTargetGroup(w http.ResponseWriter, r *http.Request) {
	if _, ok := requiredMember(w, r, "Name"); !ok {
		return
	}

	req, err := createTargetGroupRequest(r.Form)
	if err != nil {
		handleELBError(w, err)

		return
	}

	tg, err := s.storage.CreateTargetGroup(r.Context(), req)
	if err != nil {
		handleELBError(w, err)

		return
	}

	writeELBXMLResponse(w, XMLCreateTargetGroupResponse{
		Xmlns: elbXMLNS,
		Result: XMLCreateTargetGroupResult{
			TargetGroups: XMLTargetGroups{
				Members: []XMLTargetGroup{convertToXMLTargetGroup(tg)},
			},
		},
		ResponseMetadata: XMLResponseMetadata{RequestID: uuid.New().String()},
	})
}

// DeleteTargetGroup handles the DeleteTargetGroup action.
func (s *Service) DeleteTargetGroup(w http.ResponseWriter, r *http.Request) {
	arn, ok := requiredMember(w, r, fieldTargetGroupArn)
	if !ok {
		return
	}

	if err := s.storage.DeleteTargetGroup(r.Context(), arn); err != nil {
		handleELBError(w, err)

		return
	}

	writeELBXMLResponse(w, XMLDeleteTargetGroupResponse{
		Xmlns:            elbXMLNS,
		Result:           XMLDeleteTargetGroupResult{},
		ResponseMetadata: XMLResponseMetadata{RequestID: uuid.New().String()},
	})
}

// DescribeTargetGroups handles the DescribeTargetGroups action.
func (s *Service) DescribeTargetGroups(w http.ResponseWriter, r *http.Request) {
	tgs, next, err := s.targetGroupPage(r.Context(), r.Form)
	if err != nil {
		handleELBError(w, err)

		return
	}

	xmlTgs := make([]XMLTargetGroup, 0, len(tgs))
	for _, tg := range tgs {
		xmlTgs = append(xmlTgs, convertToXMLTargetGroup(tg))
	}

	writeELBXMLResponse(w, XMLDescribeTargetGroupsResponse{
		Xmlns: elbXMLNS,
		Result: XMLDescribeTargetGroupsResult{
			TargetGroups: XMLTargetGroups{Members: xmlTgs},
			NextMarker:   next,
		},
		ResponseMetadata: XMLResponseMetadata{RequestID: uuid.New().String()},
	})
}

// RegisterTargets handles the RegisterTargets action.
func (s *Service) RegisterTargets(w http.ResponseWriter, r *http.Request) {
	arn, ok := requiredMember(w, r, fieldTargetGroupArn)
	if !ok {
		return
	}

	targets, err := targetList(r.Form)
	if err != nil {
		handleELBError(w, err)

		return
	}

	if err := s.storage.RegisterTargets(r.Context(), arn, targets); err != nil {
		handleELBError(w, err)

		return
	}

	writeELBXMLResponse(w, XMLRegisterTargetsResponse{
		Xmlns:            elbXMLNS,
		Result:           XMLRegisterTargetsResult{},
		ResponseMetadata: XMLResponseMetadata{RequestID: uuid.New().String()},
	})
}

// DeregisterTargets handles the DeregisterTargets action.
func (s *Service) DeregisterTargets(w http.ResponseWriter, r *http.Request) {
	arn, ok := requiredMember(w, r, fieldTargetGroupArn)
	if !ok {
		return
	}

	targets, err := targetList(r.Form)
	if err != nil {
		handleELBError(w, err)

		return
	}

	if err := s.storage.DeregisterTargets(r.Context(), arn, targets); err != nil {
		handleELBError(w, err)

		return
	}

	writeELBXMLResponse(w, XMLDeregisterTargetsResponse{
		Xmlns:            elbXMLNS,
		Result:           XMLDeregisterTargetsResult{},
		ResponseMetadata: XMLResponseMetadata{RequestID: uuid.New().String()},
	})
}

// CreateListener handles the CreateListener action.
func (s *Service) CreateListener(w http.ResponseWriter, r *http.Request) {
	if _, ok := requiredMember(w, r, "LoadBalancerArn"); !ok {
		return
	}

	req, err := createListenerRequest(r.Form)
	if err != nil {
		handleELBError(w, err)

		return
	}

	listener, err := s.storage.CreateListener(r.Context(), req)
	if err != nil {
		handleELBError(w, err)

		return
	}

	writeELBXMLResponse(w, XMLCreateListenerResponse{
		Xmlns: elbXMLNS,
		Result: XMLCreateListenerResult{
			Listeners: XMLListeners{
				Members: []XMLListener{convertToXMLListener(listener)},
			},
		},
		ResponseMetadata: XMLResponseMetadata{RequestID: uuid.New().String()},
	})
}

// DeleteListener handles the DeleteListener action.
func (s *Service) DeleteListener(w http.ResponseWriter, r *http.Request) {
	arn, ok := requiredMember(w, r, "ListenerArn")
	if !ok {
		return
	}

	if err := s.storage.DeleteListener(r.Context(), arn); err != nil {
		handleELBError(w, err)

		return
	}

	writeELBXMLResponse(w, XMLDeleteListenerResponse{
		Xmlns:            elbXMLNS,
		Result:           XMLDeleteListenerResult{},
		ResponseMetadata: XMLResponseMetadata{RequestID: uuid.New().String()},
	})
}

// CreateRule handles the CreateRule action.
func (s *Service) CreateRule(w http.ResponseWriter, r *http.Request) {
	listenerArn := r.Form.Get("ListenerArn")
	priority := r.Form.Get("Priority")

	if listenerArn == "" || priority == "" {
		writeELBError(w, errInvalidParameter, "ListenerArn and Priority are required", http.StatusBadRequest)

		return
	}

	actions, actionsErr := actionList(r.Form, "Actions")
	tags, tagErr := newTags(r.Form)

	if err := errors.Join(actionsErr, tagErr); err != nil {
		handleELBError(w, err)

		return
	}

	rule, err := s.storage.CreateRule(r.Context(), listenerArn, priority, conditionList(r.Form), actions)
	if err != nil {
		handleELBError(w, err)

		return
	}

	if len(tags) > 0 {
		if err := s.storage.AddTags(r.Context(), []string{rule.RuleArn}, tags); err != nil {
			handleELBError(w, err)

			return
		}
	}

	writeELBXMLResponse(w, XMLCreateRuleResponse{
		Xmlns:            elbXMLNS,
		Result:           XMLCreateRuleResult{Rules: XMLRules{Members: []XMLRule{convertRuleToXML(rule)}}},
		ResponseMetadata: XMLResponseMetadata{RequestID: uuid.New().String()},
	})
}

// DescribeRules handles the DescribeRules action.
func (s *Service) DescribeRules(w http.ResponseWriter, r *http.Request) {
	rules, next, err := s.rulePage(r.Context(), r.Form)
	if err != nil {
		handleELBError(w, err)

		return
	}

	writeELBXMLResponse(w, XMLDescribeRulesResponse{
		Xmlns:            elbXMLNS,
		Result:           XMLDescribeRulesResult{Rules: XMLRules{Members: convertRulesToXML(rules)}, NextMarker: next},
		ResponseMetadata: XMLResponseMetadata{RequestID: uuid.New().String()},
	})
}

// ModifyRule handles the ModifyRule action.
func (s *Service) ModifyRule(w http.ResponseWriter, r *http.Request) {
	ruleArn, ok := requiredMember(w, r, "RuleArn")
	if !ok {
		return
	}

	actions, err := actionList(r.Form, "Actions")
	if err != nil {
		handleELBError(w, err)

		return
	}

	rule, err := s.storage.ModifyRule(r.Context(), ruleArn, conditionList(r.Form), actions)
	if err != nil {
		handleELBError(w, err)

		return
	}

	writeELBXMLResponse(w, XMLModifyRuleResponse{
		Xmlns:            elbXMLNS,
		Result:           XMLModifyRuleResult{Rules: XMLRules{Members: []XMLRule{convertRuleToXML(rule)}}},
		ResponseMetadata: XMLResponseMetadata{RequestID: uuid.New().String()},
	})
}

// DeleteRule handles the DeleteRule action.
func (s *Service) DeleteRule(w http.ResponseWriter, r *http.Request) {
	ruleArn, ok := requiredMember(w, r, "RuleArn")
	if !ok {
		return
	}

	if err := s.storage.DeleteRule(r.Context(), ruleArn); err != nil {
		handleELBError(w, err)

		return
	}

	writeELBXMLResponse(w, XMLDeleteRuleResponse{
		Xmlns:            elbXMLNS,
		ResponseMetadata: XMLResponseMetadata{RequestID: uuid.New().String()},
	})
}

// SetRulePriorities handles the SetRulePriorities action.
func (s *Service) SetRulePriorities(w http.ResponseWriter, r *http.Request) {
	priorities := rulePriorities(r.Form)
	if len(priorities) == 0 {
		writeELBError(w, errInvalidParameter, "RulePriorities is required", http.StatusBadRequest)

		return
	}

	rules, err := s.storage.SetRulePriorities(r.Context(), priorities)
	if err != nil {
		handleELBError(w, err)

		return
	}

	writeELBXMLResponse(w, XMLSetRulePrioritiesResponse{
		Xmlns:            elbXMLNS,
		Result:           XMLSetRulePrioritiesResult{Rules: XMLRules{Members: convertRulesToXML(rules)}},
		ResponseMetadata: XMLResponseMetadata{RequestID: uuid.New().String()},
	})
}

// convertRuleToXML converts a Rule to its XML form.
func convertRuleToXML(rule *Rule) XMLRule {
	conds := make([]XMLRuleCondition, 0, len(rule.Conditions))
	for i := range rule.Conditions {
		conds = append(conds, conditionToXML(&rule.Conditions[i]))
	}

	actions := make([]XMLAction, 0, len(rule.Actions))
	for i := range rule.Actions {
		actions = append(actions, convertActionToXML(&rule.Actions[i]))
	}

	return XMLRule{
		RuleArn:    rule.RuleArn,
		Priority:   rule.Priority,
		Conditions: XMLRuleConditions{Members: conds},
		Actions:    XMLActions{Members: actions},
		IsDefault:  rule.IsDefault,
	}
}

// conditionToXML serializes one condition with both the legacy Values field
// and the typed config child the AWS provider expects to be non-nil.
func conditionToXML(c *RuleCondition) XMLRuleCondition {
	values := XMLRuleValues{Members: append([]string(nil), c.Values...)}

	var regex *XMLRuleValues
	if len(c.RegexValues) > 0 {
		regex = &XMLRuleValues{Members: append([]string(nil), c.RegexValues...)}
	}

	cfg := &XMLRuleValuesConfig{Values: values, RegexValues: regex}
	out := XMLRuleCondition{Field: c.Field, Values: values}

	switch c.Field {
	case "host-header":
		out.HostHeaderConfig = cfg
	case "path-pattern":
		out.PathPatternConfig = cfg
	case "http-request-method":
		out.HTTPRequestMethodConfig = cfg
	case "source-ip":
		out.SourceIPConfig = cfg
	case "http-header":
		out.HTTPHeaderConfig = &XMLHTTPHeaderConfig{HTTPHeaderName: c.HTTPHeaderName, Values: values, RegexValues: regex}
	case "query-string":
		out.QueryStringConfig = &XMLQueryStringConfig{
			Values: XMLQueryStringKVPairs{Members: append([]QueryStringPair(nil), c.QueryStrings...)},
		}
	}

	return out
}

func convertRulesToXML(rules []Rule) []XMLRule {
	out := make([]XMLRule, 0, len(rules))
	for i := range rules {
		out = append(out, convertRuleToXML(&rules[i]))
	}

	return out
}

// DispatchAction routes the request to the appropriate handler based on Action parameter.
func (s *Service) DispatchAction(w http.ResponseWriter, r *http.Request) {
	action := extractAction(r)
	handler := s.getActionHandler(action)

	if handler == nil {
		writeELBError(w, errInvalidAction, fmt.Sprintf("The action '%s' is not valid", action), http.StatusBadRequest)

		return
	}

	// The handlers read r.Form.
	if err := r.ParseForm(); err != nil {
		writeELBError(w, errInvalidParameter, "Failed to parse form data", http.StatusBadRequest)

		return
	}

	handler(w, r)
}

// getActionHandler returns the handler function for the given action.
func (s *Service) getActionHandler(action string) func(http.ResponseWriter, *http.Request) {
	handlers := map[string]func(http.ResponseWriter, *http.Request){
		"CreateLoadBalancer":             s.CreateLoadBalancer,
		"DeleteLoadBalancer":             s.DeleteLoadBalancer,
		"DescribeLoadBalancers":          s.DescribeLoadBalancers,
		"SetSecurityGroups":              s.SetSecurityGroups,
		"SetSubnets":                     s.SetSubnets,
		"SetIpAddressType":               s.SetIPAddressType,
		"AddListenerCertificates":        s.AddListenerCertificates,
		"RemoveListenerCertificates":     s.RemoveListenerCertificates,
		"DescribeListenerCertificates":   s.DescribeListenerCertificates,
		"DescribeSSLPolicies":            s.DescribeSSLPolicies,
		"DescribeAccountLimits":          s.DescribeAccountLimits,
		"CreateTargetGroup":              s.CreateTargetGroup,
		"ModifyTargetGroup":              s.ModifyTargetGroup,
		"DeleteTargetGroup":              s.DeleteTargetGroup,
		"DescribeTargetGroups":           s.DescribeTargetGroups,
		"RegisterTargets":                s.RegisterTargets,
		"DeregisterTargets":              s.DeregisterTargets,
		"CreateListener":                 s.CreateListener,
		"DeleteListener":                 s.DeleteListener,
		"CreateRule":                     s.CreateRule,
		"DescribeRules":                  s.DescribeRules,
		"ModifyRule":                     s.ModifyRule,
		"DeleteRule":                     s.DeleteRule,
		"SetRulePriorities":              s.SetRulePriorities,
		"ModifyLoadBalancerAttributes":   s.ModifyLoadBalancerAttributes,
		"DescribeLoadBalancerAttributes": s.DescribeLoadBalancerAttributes,
		"ModifyTargetGroupAttributes":    s.ModifyTargetGroupAttributes,
		"DescribeTargetGroupAttributes":  s.DescribeTargetGroupAttributes,
		"DescribeListeners":              s.DescribeListeners,
		"ModifyListener":                 s.ModifyListener,
		"DescribeTargetHealth":           s.DescribeTargetHealth,
		"DescribeTags":                   s.DescribeTags,
		"AddTags":                        s.AddTags,
		"RemoveTags":                     s.RemoveTags,
		"DescribeCapacityReservation":    s.DescribeCapacityReservation,
		"DescribeListenerAttributes":     s.DescribeListenerAttributes,
		"ModifyListenerAttributes":       s.ModifyListenerAttributes,
	}

	return handlers[action]
}

// DescribeTags returns tag descriptions for requested ResourceArns.
func (s *Service) DescribeTags(w http.ResponseWriter, r *http.Request) {
	arns := stringList(r.Form, "ResourceArns")

	tagsByARN, err := s.storage.DescribeTags(r.Context(), arns)
	if err != nil {
		handleELBError(w, err)

		return
	}

	descs := make([]XMLTagDescription, 0, len(arns))

	for _, arn := range arns {
		descs = append(descs, XMLTagDescription{ResourceArn: arn, Tags: xmlTags(tagsByARN[arn])})
	}

	writeELBXMLResponse(w, XMLDescribeTagsResponse{
		Xmlns:              elbXMLNS,
		DescribeTagsResult: XMLDescribeTagsResult{TagDescriptions: XMLTagDescriptions{Members: descs}},
		ResponseMetadata:   XMLResponseMetadata{RequestID: uuid.New().String()},
	})
}

// DescribeCapacityReservation returns an empty capacity reservation block.
// The AWS provider reads this on every load balancer read; we don't model
// reserved capacity, so we omit MinimumLoadBalancerCapacity entirely (a
// CapacityUnits=0 child block triggers perpetual drift).
func (s *Service) DescribeCapacityReservation(w http.ResponseWriter, r *http.Request) {
	if err := s.requireLoadBalancer(r.Context(), r.Form.Get("LoadBalancerArn")); err != nil {
		handleELBError(w, err)

		return
	}

	writeELBXMLResponse(w, XMLDescribeCapacityReservationResponse{
		Xmlns:            elbXMLNS,
		ResponseMetadata: XMLResponseMetadata{RequestID: uuid.New().String()},
	})
}

// AddTags attaches or updates tags on ELBv2 resources.
func (s *Service) AddTags(w http.ResponseWriter, r *http.Request) {
	tags := tagList(r.Form)

	if key, dup := duplicateTagKey(tags); dup {
		writeELBError(w, errDuplicateTagKeys, "Duplicate tag key '"+key+"'", http.StatusBadRequest)

		return
	}

	if err := s.storage.AddTags(r.Context(), stringList(r.Form, "ResourceArns"), tagMap(tags)); err != nil {
		handleELBError(w, err)

		return
	}

	writeELBXMLResponse(w, XMLAddTagsResponse{
		Xmlns:            elbXMLNS,
		ResponseMetadata: XMLResponseMetadata{RequestID: uuid.New().String()},
	})
}

// RemoveTags detaches tags from ELBv2 resources.
func (s *Service) RemoveTags(w http.ResponseWriter, r *http.Request) {
	err := s.storage.RemoveTags(r.Context(), stringList(r.Form, "ResourceArns"), stringList(r.Form, "TagKeys"))
	if err != nil {
		handleELBError(w, err)

		return
	}

	writeELBXMLResponse(w, XMLRemoveTagsResponse{
		Xmlns:            elbXMLNS,
		ResponseMetadata: XMLResponseMetadata{RequestID: uuid.New().String()},
	})
}

// duplicateTagKey reports the first key that appears more than once.
func duplicateTagKey(tags []tagPair) (string, bool) {
	seen := make(map[string]struct{}, len(tags))

	for _, tag := range tags {
		if _, ok := seen[tag.Key]; ok {
			return tag.Key, true
		}

		seen[tag.Key] = struct{}{}
	}

	return "", false
}

func xmlTags(tags map[string]string) XMLTagList {
	items := make([]XMLTagMember, 0, len(tags))
	for _, key := range slices.Sorted(maps.Keys(tags)) {
		items = append(items, XMLTagMember{Key: key, Value: tags[key]})
	}

	return XMLTagList{Items: items}
}

// Helper functions.

// convertToXMLLoadBalancer converts a LoadBalancer to XMLLoadBalancer.
func convertToXMLLoadBalancer(lb *LoadBalancer) XMLLoadBalancer {
	return XMLLoadBalancer{
		LoadBalancerArn:              lb.LoadBalancerArn,
		DNSName:                      lb.DNSName,
		CanonicalHostedZoneID:        lb.CanonicalHostedZoneID,
		CreatedTime:                  lb.CreatedTime.UTC().Format("2006-01-02T15:04:05.000Z"),
		LoadBalancerName:             lb.LoadBalancerName,
		Scheme:                       lb.Scheme,
		VpcID:                        lb.VpcID,
		State:                        XMLLoadBalancerState{Code: lb.State.Code, Reason: lb.State.Reason},
		Type:                         lb.Type,
		AvailabilityZones:            convertToXMLZones(lb.AvailabilityZones),
		SecurityGroups:               XMLSecurityGroups{Members: lb.SecurityGroups},
		IPAddressType:                lb.IPAddressType,
		PrivateLinkInboundRules:      lb.privateLinkInboundRules(),
		EnablePrefixForIpv6SourceNat: lb.EnablePrefixForIpv6SourceNat,
	}
}

func convertToXMLZones(zones []AvailabilityZone) XMLAvailabilityZones {
	out := make([]XMLAvailabilityZone, 0, len(zones))

	for _, az := range zones {
		zone := XMLAvailabilityZone{
			ZoneName: az.ZoneName,
			SubnetID: az.SubnetID,
		}
		if len(az.LoadBalancerAddr) > 0 {
			zone.LoadBalancerAddresses = &XMLLoadBalancerAddresses{Members: az.LoadBalancerAddr}
		}

		if len(az.SourceNatIpv6Prefixes) > 0 {
			zone.SourceNatIpv6Prefixes = &XMLRuleValues{Members: az.SourceNatIpv6Prefixes}
		}

		out = append(out, zone)
	}

	return XMLAvailabilityZones{Members: out}
}

// convertToXMLTargetGroup converts a TargetGroup to XMLTargetGroup.
func convertToXMLTargetGroup(tg *TargetGroup) XMLTargetGroup {
	return XMLTargetGroup{
		TargetGroupArn:             tg.TargetGroupArn,
		TargetGroupName:            tg.TargetGroupName,
		Protocol:                   tg.Protocol,
		Port:                       tg.Port,
		VpcID:                      tg.VpcID,
		HealthCheckEnabled:         tg.HealthCheckEnabled,
		HealthCheckIntervalSeconds: tg.HealthCheckIntervalSeconds,
		HealthCheckPath:            tg.HealthCheckPath,
		HealthCheckPort:            tg.HealthCheckPort,
		HealthCheckProtocol:        tg.HealthCheckProtocol,
		HealthCheckTimeoutSeconds:  tg.HealthCheckTimeoutSeconds,
		HealthyThresholdCount:      tg.HealthyThresholdCount,
		UnhealthyThresholdCount:    tg.UnhealthyThresholdCount,
		Matcher:                    xmlMatcher(tg.Matcher, tg.GrpcCode),
		ProtocolVersion:            tg.ProtocolVersion,
		IPAddressType:              tg.IPAddressType,
		TargetType:                 tg.TargetType,
		LoadBalancerArns:           XMLLoadBalancerArns{Members: tg.LoadBalancerArns},
	}
}

func xmlMatcher(httpCode, grpcCode string) *XMLMatcher {
	if httpCode == "" && grpcCode == "" {
		return nil
	}

	return &XMLMatcher{HTTPCode: httpCode, GrpcCode: grpcCode}
}

// convertActionToXML serialises an Action for the wire. The legacy
// single-target form (TargetGroupArn) and the weighted form
// (ForwardConfig with TargetGroupTuples) are both honoured; whichever
// the caller supplied gets echoed back. Order is included only when
// non-zero so single-action listeners don't emit a redundant <Order>0.
func convertActionToXML(a *Action) XMLAction {
	out := XMLAction{
		Type:                      a.Type,
		TargetGroupArn:            a.TargetGroupArn,
		Order:                     a.Order,
		RedirectConfig:            a.RedirectConfig,
		FixedResponseConfig:       a.FixedResponseConfig,
		AuthenticateOidcConfig:    a.AuthenticateOidcConfig,
		AuthenticateCognitoConfig: a.AuthenticateCognitoConfig,
		JwtValidationConfig:       a.JwtValidationConfig,
	}

	if a.ForwardConfig == nil {
		return out
	}

	tuples := make([]XMLTargetGroupTuple, 0, len(a.ForwardConfig.TargetGroups))
	for _, t := range a.ForwardConfig.TargetGroups {
		tuples = append(tuples, XMLTargetGroupTuple(t))
	}

	cfg := &XMLForwardActionConfig{
		TargetGroups: XMLTargetGroupTuples{Members: tuples},
	}

	if s := a.ForwardConfig.StickinessConfig; s != nil {
		cfg.TargetGroupStickinessConfig = &XMLTargetGroupStickinessConfig{
			Enabled:         s.Enabled,
			DurationSeconds: s.DurationSeconds,
		}
	}

	out.ForwardConfig = cfg

	return out
}

// convertToXMLListener converts a Listener to XMLListener.
func convertToXMLListener(l *Listener) XMLListener {
	actions := make([]XMLAction, 0, len(l.DefaultActions))
	for i := range l.DefaultActions {
		actions = append(actions, convertActionToXML(&l.DefaultActions[i]))
	}

	out := XMLListener{
		ListenerArn:          l.ListenerArn,
		LoadBalancerArn:      l.LoadBalancerArn,
		Port:                 l.Port,
		Protocol:             l.Protocol,
		DefaultActions:       XMLActions{Members: actions},
		SslPolicy:            l.SslPolicy,
		MutualAuthentication: l.MutualAuthentication,
	}

	if len(l.Certificates) > 0 {
		out.Certificates = &XMLCertificates{Members: l.Certificates}
	}

	if len(l.AlpnPolicy) > 0 {
		out.AlpnPolicy = &XMLRuleValues{Members: l.AlpnPolicy}
	}

	return out
}

// extractAction extracts the action name from the request.
func extractAction(r *http.Request) string {
	// Try X-Amz-Target header (format: "ElasticLoadBalancing.ActionName").
	target := r.Header.Get("X-Amz-Target")
	if target != "" {
		if idx := strings.LastIndex(target, "."); idx >= 0 {
			return target[idx+1:]
		}
	}

	// Fallback to URL query parameter.
	return r.URL.Query().Get("Action")
}

// writeELBXMLResponse writes an XML response with HTTP 200 OK.
func writeELBXMLResponse(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "text/xml; charset=utf-8")
	w.Header().Set("x-amzn-RequestId", uuid.New().String())
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(xml.Header))
	_ = xml.NewEncoder(w).Encode(v)
}

// writeELBError writes an ELB error response in XML format.
func writeELBError(w http.ResponseWriter, code, message string, status int) {
	requestID := uuid.New().String()

	w.Header().Set("Content-Type", "text/xml; charset=utf-8")
	w.Header().Set("x-amzn-RequestId", requestID)
	w.WriteHeader(status)
	_, _ = w.Write([]byte(xml.Header))
	_ = xml.NewEncoder(w).Encode(XMLErrorResponse{
		Error: XMLError{
			Type:    "Sender",
			Code:    code,
			Message: message,
		},
		RequestID: requestID,
	})
}

// handleELBError handles ELB errors and writes the appropriate response.
func handleELBError(w http.ResponseWriter, err error) {
	var elbErr *Error
	if errors.As(err, &elbErr) {
		writeELBError(w, elbErr.Code, elbErr.Message, http.StatusBadRequest)

		return
	}

	writeELBError(w, errInternalError, "Internal server error", http.StatusInternalServerError)
}

// ModifyLoadBalancerAttributes handles the ModifyLoadBalancerAttributes action.
func (s *Service) ModifyLoadBalancerAttributes(w http.ResponseWriter, r *http.Request) {
	arn, ok := requiredMember(w, r, "LoadBalancerArn")
	if !ok {
		return
	}

	updated, err := s.storage.ModifyLoadBalancerAttributes(r.Context(), arn, attributeMap(r.Form))
	if err != nil {
		handleELBError(w, err)

		return
	}

	writeELBXMLResponse(w, XMLModifyLoadBalancerAttributesResponse{
		Xmlns:            elbXMLNS,
		Result:           XMLModifyLoadBalancerAttributesResult{Attributes: attributesToXML(updated)},
		ResponseMetadata: XMLResponseMetadata{RequestID: uuid.New().String()},
	})
}

// DescribeLoadBalancerAttributes handles the DescribeLoadBalancerAttributes action.
func (s *Service) DescribeLoadBalancerAttributes(w http.ResponseWriter, r *http.Request) {
	arn, ok := requiredMember(w, r, "LoadBalancerArn")
	if !ok {
		return
	}

	attrs, err := s.storage.DescribeLoadBalancerAttributes(r.Context(), arn)
	if err != nil {
		handleELBError(w, err)

		return
	}

	writeELBXMLResponse(w, XMLDescribeLoadBalancerAttributesResponse{
		Xmlns:            elbXMLNS,
		Result:           XMLDescribeLoadBalancerAttributesResult{Attributes: attributesToXML(attrs)},
		ResponseMetadata: XMLResponseMetadata{RequestID: uuid.New().String()},
	})
}

// ModifyTargetGroupAttributes handles the ModifyTargetGroupAttributes action.
func (s *Service) ModifyTargetGroupAttributes(w http.ResponseWriter, r *http.Request) {
	arn, ok := requiredMember(w, r, fieldTargetGroupArn)
	if !ok {
		return
	}

	updated, err := s.storage.ModifyTargetGroupAttributes(r.Context(), arn, attributeMap(r.Form))
	if err != nil {
		handleELBError(w, err)

		return
	}

	writeELBXMLResponse(w, XMLModifyTargetGroupAttributesResponse{
		Xmlns:            elbXMLNS,
		Result:           XMLModifyTargetGroupAttributesResult{Attributes: attributesToXML(updated)},
		ResponseMetadata: XMLResponseMetadata{RequestID: uuid.New().String()},
	})
}

// DescribeTargetGroupAttributes handles the DescribeTargetGroupAttributes action.
func (s *Service) DescribeTargetGroupAttributes(w http.ResponseWriter, r *http.Request) {
	arn, ok := requiredMember(w, r, fieldTargetGroupArn)
	if !ok {
		return
	}

	attrs, err := s.storage.DescribeTargetGroupAttributes(r.Context(), arn)
	if err != nil {
		handleELBError(w, err)

		return
	}

	writeELBXMLResponse(w, XMLDescribeTargetGroupAttributesResponse{
		Xmlns:            elbXMLNS,
		Result:           XMLDescribeTargetGroupAttributesResult{Attributes: attributesToXML(attrs)},
		ResponseMetadata: XMLResponseMetadata{RequestID: uuid.New().String()},
	})
}

// attributesToXML converts a name->value map to the XML wire shape, sorted
// by key for deterministic output.
func attributesToXML(attrs map[string]string) XMLAttributePairs {
	members := make([]XMLAttributePair, 0, len(attrs))
	for _, k := range slices.Sorted(maps.Keys(attrs)) {
		members = append(members, XMLAttributePair{Key: k, Value: attrs[k]})
	}

	return XMLAttributePairs{Members: members}
}

// DescribeListeners handles the DescribeListeners action.
func (s *Service) DescribeListeners(w http.ResponseWriter, r *http.Request) {
	listeners, next, err := s.listenerPage(r.Context(), r.Form)
	if err != nil {
		handleELBError(w, err)

		return
	}

	xmlListeners := make([]XMLListener, 0, len(listeners))
	for _, l := range listeners {
		xmlListeners = append(xmlListeners, convertToXMLListener(l))
	}

	writeELBXMLResponse(w, XMLDescribeListenersResponse{
		Xmlns:            elbXMLNS,
		Result:           XMLDescribeListenersResult{Listeners: XMLListeners{Members: xmlListeners}, NextMarker: next},
		ResponseMetadata: XMLResponseMetadata{RequestID: uuid.New().String()},
	})
}

// ModifyListener handles the ModifyListener action.
func (s *Service) ModifyListener(w http.ResponseWriter, r *http.Request) {
	arn, ok := requiredMember(w, r, "ListenerArn")
	if !ok {
		return
	}

	port, portErr := intMember(r.Form, "Port")
	actions, actionsErr := actionList(r.Form, "DefaultActions")
	security, securityErr := listenerSecurity(r.Form)

	if err := errors.Join(portErr, actionsErr, securityErr); err != nil {
		handleELBError(w, err)

		return
	}

	listener, err := s.storage.ModifyListener(r.Context(), arn, port, r.Form.Get("Protocol"), actions)
	if err == nil {
		listener, err = s.storage.ModifyListenerSecurity(r.Context(), arn, security)
	}

	if err != nil {
		handleELBError(w, err)

		return
	}

	writeELBXMLResponse(w, XMLModifyListenerResponse{
		Xmlns:            elbXMLNS,
		Result:           XMLModifyListenerResult{Listeners: XMLListeners{Members: []XMLListener{convertToXMLListener(listener)}}},
		ResponseMetadata: XMLResponseMetadata{RequestID: uuid.New().String()},
	})
}

// DescribeTargetHealth handles the DescribeTargetHealth action.
func (s *Service) DescribeTargetHealth(w http.ResponseWriter, r *http.Request) {
	arn, ok := requiredMember(w, r, fieldTargetGroupArn)
	if !ok {
		return
	}

	targets, err := targetList(r.Form)
	if err != nil {
		handleELBError(w, err)

		return
	}

	descriptions, err := s.storage.DescribeTargetHealth(r.Context(), arn, targets)
	if err != nil {
		handleELBError(w, err)

		return
	}

	members := make([]XMLTargetHealthDescription, 0, len(descriptions))
	for _, d := range descriptions {
		members = append(members, XMLTargetHealthDescription{
			Target: XMLTargetForHealth{
				ID:               d.Target.ID,
				Port:             d.Target.Port,
				AvailabilityZone: d.Target.AvailabilityZone,
			},
			TargetHealth: XMLTargetHealth{State: d.HealthState, Reason: d.Reason, Description: d.Description},
		})
	}

	writeELBXMLResponse(w, XMLDescribeTargetHealthResponse{
		Xmlns:            elbXMLNS,
		Result:           XMLDescribeTargetHealthResult{TargetHealthDescriptions: XMLTargetHealthDescriptions{Members: members}},
		ResponseMetadata: XMLResponseMetadata{RequestID: uuid.New().String()},
	})
}
