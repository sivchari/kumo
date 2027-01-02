package elbv2

import (
	"errors"
	"net/url"
)

// AWS rejects per-target weights outside [0, 1000]. kumo enforces the
// same range at the parser so storage never holds a weight the SDK
// would refuse to acknowledge on read.
const (
	minTargetGroupWeight = 0
	maxTargetGroupWeight = 1000
)

func createLoadBalancerRequest(form url.Values) *CreateLoadBalancerRequest {
	return &CreateLoadBalancerRequest{
		Name:           form.Get("Name"),
		Subnets:        stringList(form, "Subnets"),
		SecurityGroups: stringList(form, "SecurityGroups"),
		Scheme:         form.Get("Scheme"),
		Type:           form.Get("Type"),
		IPAddressType:  form.Get("IpAddressType"),
		Tags:           tagMap(tagList(form)),
	}
}

func createTargetGroupRequest(form url.Values) (*CreateTargetGroupRequest, error) {
	port, portErr := intMember(form, "Port")
	enabled, enabledErr := boolMember(form, "HealthCheckEnabled")
	interval, intervalErr := intMember(form, "HealthCheckIntervalSeconds")
	timeout, timeoutErr := intMember(form, "HealthCheckTimeoutSeconds")
	healthy, healthyErr := intMember(form, "HealthyThresholdCount")
	unhealthy, unhealthyErr := intMember(form, "UnhealthyThresholdCount")

	if err := errors.Join(portErr, enabledErr, intervalErr, timeoutErr, healthyErr, unhealthyErr); err != nil {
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
		Tags:                       tagMap(tagList(form)),
	}

	if code := form.Get("Matcher.HttpCode"); code != "" {
		req.Matcher = &Matcher{HTTPCode: code}
	}

	return req, nil
}

func createListenerRequest(form url.Values) (*CreateListenerRequest, error) {
	port, portErr := intMember(form, "Port")
	actions, actionsErr := actionList(form, "DefaultActions")

	if err := errors.Join(portErr, actionsErr); err != nil {
		return nil, err
	}

	return &CreateListenerRequest{
		LoadBalancerArn: form.Get("LoadBalancerArn"),
		Protocol:        form.Get("Protocol"),
		Port:            port,
		DefaultActions:  actions,
		Tags:            tagMap(tagList(form)),
	}, nil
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

		if forward := structMembers(member, "ForwardConfig"); forward != nil {
			action.ForwardConfig = forwardConfig(forward)
		}

		actions = append(actions, action)
	}

	return actions, nil
}

func forwardConfig(form url.Values) *ForwardActionConfig {
	cfg := &ForwardActionConfig{}

	for _, member := range memberList(form, "TargetGroups") {
		tuple := TargetGroupTuple{TargetGroupArn: member.Get(fieldTargetGroupArn)}

		// A weight that is no number or out of range leaves the tuple at zero.
		weight, err := intMember(member, "Weight")
		if err == nil && weight >= minTargetGroupWeight && weight <= maxTargetGroupWeight {
			tuple.Weight = weight
		}

		cfg.TargetGroups = append(cfg.TargetGroups, tuple)
	}

	if stickiness := structMembers(form, "TargetGroupStickinessConfig"); stickiness != nil {
		duration, err := intMember(stickiness, "DurationSeconds")
		if err != nil {
			duration = 0
		}

		cfg.StickinessConfig = &TargetGroupStickinessConfig{
			Enabled:         stickiness.Get("Enabled") == attrValueTrue,
			DurationSeconds: duration,
		}
	}

	return cfg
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
		condition := RuleCondition{Field: member.Get("Field"), Values: stringList(member, "Values")}

		for _, config := range conditionConfigs {
			if values := stringList(member, config+".Values"); len(values) > 0 {
				condition.Values = values
			}
		}

		conditions = append(conditions, condition)
	}

	return conditions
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
