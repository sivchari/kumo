package elbv2

import (
	"context"
	"maps"
	"strconv"
)

const (
	attrValueOff         = "off"
	attrValueNoRebalance = "no_rebalance"
	lbTypeGateway        = "gateway"
	protocolGeneve       = "GENEVE"
	protocolTCP          = "TCP"
	attrStickinessType   = "stickiness.type"
)

// The attributes that only one kind of load balancer or target group has, with
// the defaults of AWS.
var (
	applicationLoadBalancerAttributes = map[string]string{
		"idle_timeout.timeout_seconds":                             "60",
		"client_keep_alive.seconds":                                "3600",
		"routing.http.desync_mitigation_mode":                      "defensive",
		"routing.http.drop_invalid_header_fields.enabled":          attrValueFalse,
		"routing.http.preserve_host_header.enabled":                attrValueFalse,
		"routing.http.x_amzn_tls_version_and_cipher_suite.enabled": attrValueFalse,
		"routing.http.x_amzn_tls_kx.enabled":                       attrValueFalse,
		"routing.http.xff_client_port.enabled":                     attrValueFalse,
		"routing.http.xff_header_processing.mode":                  "append",
		"routing.http2.enabled":                                    attrValueTrue,
		"waf.fail_open.enabled":                                    attrValueFalse,
	}
	networkLoadBalancerAttributes = map[string]string{
		"dns_record.client_routing_policy":       "any_availability_zone",
		"secondary_ips.auto_assigned.per_subnet": "0",
	}
	// balancedTargetAttributes belong to the groups of Application and Network
	// Load Balancers.
	balancedTargetAttributes = map[string]string{
		"load_balancing.cross_zone.enabled":                                              "use_load_balancer_configuration",
		"target_group_health.dns_failover.minimum_healthy_targets.count":                 "1",
		"target_group_health.dns_failover.minimum_healthy_targets.percentage":            attrValueOff,
		"target_group_health.unhealthy_state_routing.minimum_healthy_targets.count":      "1",
		"target_group_health.unhealthy_state_routing.minimum_healthy_targets.percentage": attrValueOff,
	}
	applicationTargetAttributes = map[string]string{
		attrStickinessType:                            "lb_cookie",
		"stickiness.lb_cookie.duration_seconds":       "86400",
		"stickiness.app_cookie.cookie_name":           "",
		"stickiness.app_cookie.duration_seconds":      "86400",
		"slow_start.duration_seconds":                 "0",
		"load_balancing.algorithm.type":               "round_robin",
		"load_balancing.algorithm.anomaly_mitigation": attrValueOff,
	}
	networkTargetAttributes = map[string]string{
		attrStickinessType:          "source_ip",
		"proxy_protocol_v2.enabled": attrValueFalse,
		"target_health_state.unhealthy.connection_termination.enabled": attrValueTrue,
		"target_health_state.unhealthy.draining_interval_seconds":      "0",
	}
	gatewayTargetAttributes = map[string]string{
		attrStickinessType:                         "source_ip_dest_ip",
		"target_failover.on_deregistration":        attrValueNoRebalance,
		"target_failover.on_unhealthy":             attrValueNoRebalance,
		"send_tcp_reset.on_unhealthy.enabled":      attrValueFalse,
		"send_tcp_reset.on_deregistration.enabled": attrValueFalse,
	}
)

// logAttributes returns the attributes of a log that goes to S3.
func logAttributes(name string) map[string]string {
	return map[string]string{
		name + ".s3.enabled": attrValueFalse,
		name + ".s3.bucket":  "",
		name + ".s3.prefix":  "",
	}
}

// defaultLoadBalancerAttributes returns the attributes that AWS gives a load
// balancer of the type and scheme.
func defaultLoadBalancerAttributes(lbType, scheme string) map[string]string {
	out := map[string]string{
		"deletion_protection.enabled":       attrValueFalse,
		"load_balancing.cross_zone.enabled": strconv.FormatBool(lbType == lbTypeApplication),
	}
	if lbType == lbTypeGateway {
		return out
	}

	maps.Copy(out, logAttributes("access_logs"))
	out["ipv6.deny_all_igw_traffic"] = strconv.FormatBool(scheme == "internal")
	out["zonal_shift.config.enabled"] = attrValueFalse

	if lbType != lbTypeApplication {
		maps.Copy(out, networkLoadBalancerAttributes)

		return out
	}

	maps.Copy(out, applicationLoadBalancerAttributes)
	maps.Copy(out, logAttributes("connection_logs"))
	maps.Copy(out, logAttributes("health_check_logs"))

	return out
}

// defaultTargetGroupAttributes returns the attributes that AWS gives a target
// group of the protocol and target type.
func defaultTargetGroupAttributes(tg *TargetGroup) map[string]string {
	if tg.TargetType == targetTypeLambda {
		return map[string]string{"lambda.multi_value_headers.enabled": attrValueFalse}
	}

	out := map[string]string{
		"deregistration_delay.timeout_seconds": "300",
		"stickiness.enabled":                   attrValueFalse,
	}

	switch tg.Protocol {
	case protocolGeneve:
		maps.Copy(out, gatewayTargetAttributes)
	case protocolHTTP, protocolHTTPS:
		maps.Copy(out, balancedTargetAttributes)
		maps.Copy(out, applicationTargetAttributes)
		addVersionAttributes(out, tg.ProtocolVersion)
	default:
		maps.Copy(out, balancedTargetAttributes)
		maps.Copy(out, networkTargetAttributes)
		addNetworkAttributes(out, tg)
	}

	return out
}

func addVersionAttributes(out map[string]string, protocolVersion string) {
	if protocolVersion == "HTTP2" {
		out["waf.http2.traffic_inspection_behavior"] = "inspect_immediately"
	}

	if protocolVersion == "HTTP2" || protocolVersion == protocolVersionGRPC {
		out["routing.http2.rst_stream_error_forwarding.enabled"] = attrValueFalse
	}
}

// addNetworkAttributes adds the defaults that depend on the protocol and the
// target type of a Network Load Balancer group.
func addNetworkAttributes(out map[string]string, tg *TargetGroup) {
	datagram := tg.Protocol == "UDP" || tg.Protocol == "TCP_UDP"
	out["deregistration_delay.connection_termination.enabled"] = strconv.FormatBool(datagram)

	hidesClient := tg.TargetType == "ip" && (tg.Protocol == protocolTCP || tg.Protocol == "TLS")
	out["preserve_client_ip.enabled"] = strconv.FormatBool(!hidesClient)
}

// allAttributes returns the defaults of the load balancer overlaid with what
// was set on it.
func (lb *LoadBalancer) allAttributes() map[string]string {
	out := defaultLoadBalancerAttributes(lb.Type, lb.Scheme)
	maps.Copy(out, lb.Attributes)

	return out
}

// allAttributes returns the defaults of the target group overlaid with what was
// set on it.
func (tg *TargetGroup) allAttributes() map[string]string {
	out := defaultTargetGroupAttributes(tg)
	maps.Copy(out, tg.Attributes)

	return out
}

// ModifyLoadBalancerAttributes upserts attributes on a load balancer.
func (m *MemoryStorage) ModifyLoadBalancerAttributes(_ context.Context, lbArn string, attrs map[string]string) (map[string]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	lb, ok := m.LoadBalancers[lbArn]
	if !ok {
		return nil, &Error{Code: errLoadBalancerNotFound, Message: "Load balancer '" + lbArn + "' not found"}
	}

	if lb.Attributes == nil {
		lb.Attributes = map[string]string{}
	}

	maps.Copy(lb.Attributes, attrs)
	m.saveLocked()

	return lb.allAttributes(), nil
}

// DescribeLoadBalancerAttributes returns the attributes of a load balancer.
func (m *MemoryStorage) DescribeLoadBalancerAttributes(_ context.Context, lbArn string) (map[string]string, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	lb, ok := m.LoadBalancers[lbArn]
	if !ok {
		return nil, &Error{Code: errLoadBalancerNotFound, Message: "Load balancer '" + lbArn + "' not found"}
	}

	return lb.allAttributes(), nil
}

// ModifyTargetGroupAttributes upserts attributes on a target group.
func (m *MemoryStorage) ModifyTargetGroupAttributes(_ context.Context, tgArn string, attrs map[string]string) (map[string]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	tg, ok := m.TargetGroups[tgArn]
	if !ok {
		return nil, &Error{Code: errTargetGroupNotFound, Message: "Target group '" + tgArn + "' not found"}
	}

	if tg.Attributes == nil {
		tg.Attributes = map[string]string{}
	}

	maps.Copy(tg.Attributes, attrs)
	m.saveLocked()

	return tg.allAttributes(), nil
}

// DescribeTargetGroupAttributes returns the attributes of a target group.
func (m *MemoryStorage) DescribeTargetGroupAttributes(_ context.Context, tgArn string) (map[string]string, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	tg, ok := m.TargetGroups[tgArn]
	if !ok {
		return nil, &Error{Code: errTargetGroupNotFound, Message: "Target group '" + tgArn + "' not found"}
	}

	return tg.allAttributes(), nil
}
