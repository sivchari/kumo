{
  "geneve": {
    "attributes": [
      {
        "Key": "deregistration_delay.timeout_seconds",
        "Value": "300"
      },
      {
        "Key": "send_tcp_reset.on_deregistration.enabled",
        "Value": "false"
      },
      {
        "Key": "send_tcp_reset.on_unhealthy.enabled",
        "Value": "false"
      },
      {
        "Key": "stickiness.enabled",
        "Value": "false"
      },
      {
        "Key": "stickiness.type",
        "Value": "source_ip_dest_ip"
      },
      {
        "Key": "target_failover.on_deregistration",
        "Value": "no_rebalance"
      },
      {
        "Key": "target_failover.on_unhealthy",
        "Value": "no_rebalance"
      }
    ],
    "healthCheck": [
      "TCP",
      "80",
      null,
      10,
      5,
      5,
      2,
      null
    ]
  },
  "http2": {
    "attributes": [
      {
        "Key": "deregistration_delay.timeout_seconds",
        "Value": "300"
      },
      {
        "Key": "load_balancing.algorithm.anomaly_mitigation",
        "Value": "off"
      },
      {
        "Key": "load_balancing.algorithm.type",
        "Value": "round_robin"
      },
      {
        "Key": "load_balancing.cross_zone.enabled",
        "Value": "use_load_balancer_configuration"
      },
      {
        "Key": "routing.http2.rst_stream_error_forwarding.enabled",
        "Value": "false"
      },
      {
        "Key": "slow_start.duration_seconds",
        "Value": "0"
      },
      {
        "Key": "stickiness.app_cookie.cookie_name",
        "Value": ""
      },
      {
        "Key": "stickiness.app_cookie.duration_seconds",
        "Value": "86400"
      },
      {
        "Key": "stickiness.enabled",
        "Value": "false"
      },
      {
        "Key": "stickiness.lb_cookie.duration_seconds",
        "Value": "86400"
      },
      {
        "Key": "stickiness.type",
        "Value": "lb_cookie"
      },
      {
        "Key": "target_group_health.dns_failover.minimum_healthy_targets.count",
        "Value": "1"
      },
      {
        "Key": "target_group_health.dns_failover.minimum_healthy_targets.percentage",
        "Value": "off"
      },
      {
        "Key": "target_group_health.unhealthy_state_routing.minimum_healthy_targets.count",
        "Value": "1"
      },
      {
        "Key": "target_group_health.unhealthy_state_routing.minimum_healthy_targets.percentage",
        "Value": "off"
      },
      {
        "Key": "waf.http2.traffic_inspection_behavior",
        "Value": "inspect_immediately"
      }
    ],
    "healthCheck": [
      "HTTP",
      "traffic-port",
      "/",
      30,
      5,
      5,
      2,
      {
        "HttpCode": "200"
      }
    ]
  },
  "https": {
    "attributes": [
      {
        "Key": "deregistration_delay.timeout_seconds",
        "Value": "300"
      },
      {
        "Key": "load_balancing.algorithm.anomaly_mitigation",
        "Value": "off"
      },
      {
        "Key": "load_balancing.algorithm.type",
        "Value": "round_robin"
      },
      {
        "Key": "load_balancing.cross_zone.enabled",
        "Value": "use_load_balancer_configuration"
      },
      {
        "Key": "slow_start.duration_seconds",
        "Value": "0"
      },
      {
        "Key": "stickiness.app_cookie.cookie_name",
        "Value": ""
      },
      {
        "Key": "stickiness.app_cookie.duration_seconds",
        "Value": "86400"
      },
      {
        "Key": "stickiness.enabled",
        "Value": "false"
      },
      {
        "Key": "stickiness.lb_cookie.duration_seconds",
        "Value": "86400"
      },
      {
        "Key": "stickiness.type",
        "Value": "lb_cookie"
      },
      {
        "Key": "target_group_health.dns_failover.minimum_healthy_targets.count",
        "Value": "1"
      },
      {
        "Key": "target_group_health.dns_failover.minimum_healthy_targets.percentage",
        "Value": "off"
      },
      {
        "Key": "target_group_health.unhealthy_state_routing.minimum_healthy_targets.count",
        "Value": "1"
      },
      {
        "Key": "target_group_health.unhealthy_state_routing.minimum_healthy_targets.percentage",
        "Value": "off"
      }
    ],
    "healthCheck": [
      "HTTP",
      "traffic-port",
      "/",
      30,
      5,
      5,
      2,
      {
        "HttpCode": "200"
      }
    ]
  },
  "lambda": {
    "attributes": [
      {
        "Key": "lambda.multi_value_headers.enabled",
        "Value": "false"
      }
    ],
    "healthCheck": [
      "HTTP",
      "traffic-port",
      "/",
      35,
      30,
      5,
      5,
      {
        "HttpCode": "200"
      }
    ]
  },
  "tcp": {
    "attributes": [
      {
        "Key": "deregistration_delay.connection_termination.enabled",
        "Value": "false"
      },
      {
        "Key": "deregistration_delay.timeout_seconds",
        "Value": "300"
      },
      {
        "Key": "load_balancing.cross_zone.enabled",
        "Value": "use_load_balancer_configuration"
      },
      {
        "Key": "preserve_client_ip.enabled",
        "Value": "true"
      },
      {
        "Key": "proxy_protocol_v2.enabled",
        "Value": "false"
      },
      {
        "Key": "stickiness.enabled",
        "Value": "false"
      },
      {
        "Key": "stickiness.type",
        "Value": "source_ip"
      },
      {
        "Key": "target_group_health.dns_failover.minimum_healthy_targets.count",
        "Value": "1"
      },
      {
        "Key": "target_group_health.dns_failover.minimum_healthy_targets.percentage",
        "Value": "off"
      },
      {
        "Key": "target_group_health.unhealthy_state_routing.minimum_healthy_targets.count",
        "Value": "1"
      },
      {
        "Key": "target_group_health.unhealthy_state_routing.minimum_healthy_targets.percentage",
        "Value": "off"
      },
      {
        "Key": "target_health_state.unhealthy.connection_termination.enabled",
        "Value": "true"
      },
      {
        "Key": "target_health_state.unhealthy.draining_interval_seconds",
        "Value": "0"
      }
    ],
    "healthCheck": [
      "TCP",
      "traffic-port",
      null,
      30,
      10,
      5,
      2,
      null
    ]
  },
  "tcp-http": {
    "attributes": [
      {
        "Key": "deregistration_delay.connection_termination.enabled",
        "Value": "false"
      },
      {
        "Key": "deregistration_delay.timeout_seconds",
        "Value": "300"
      },
      {
        "Key": "load_balancing.cross_zone.enabled",
        "Value": "use_load_balancer_configuration"
      },
      {
        "Key": "preserve_client_ip.enabled",
        "Value": "true"
      },
      {
        "Key": "proxy_protocol_v2.enabled",
        "Value": "false"
      },
      {
        "Key": "stickiness.enabled",
        "Value": "false"
      },
      {
        "Key": "stickiness.type",
        "Value": "source_ip"
      },
      {
        "Key": "target_group_health.dns_failover.minimum_healthy_targets.count",
        "Value": "1"
      },
      {
        "Key": "target_group_health.dns_failover.minimum_healthy_targets.percentage",
        "Value": "off"
      },
      {
        "Key": "target_group_health.unhealthy_state_routing.minimum_healthy_targets.count",
        "Value": "1"
      },
      {
        "Key": "target_group_health.unhealthy_state_routing.minimum_healthy_targets.percentage",
        "Value": "off"
      },
      {
        "Key": "target_health_state.unhealthy.connection_termination.enabled",
        "Value": "true"
      },
      {
        "Key": "target_health_state.unhealthy.draining_interval_seconds",
        "Value": "0"
      }
    ],
    "healthCheck": [
      "HTTP",
      "traffic-port",
      "/",
      30,
      6,
      5,
      2,
      {
        "HttpCode": "200-399"
      }
    ]
  },
  "tcp-ip": {
    "attributes": [
      {
        "Key": "deregistration_delay.connection_termination.enabled",
        "Value": "false"
      },
      {
        "Key": "deregistration_delay.timeout_seconds",
        "Value": "300"
      },
      {
        "Key": "load_balancing.cross_zone.enabled",
        "Value": "use_load_balancer_configuration"
      },
      {
        "Key": "preserve_client_ip.enabled",
        "Value": "false"
      },
      {
        "Key": "proxy_protocol_v2.enabled",
        "Value": "false"
      },
      {
        "Key": "stickiness.enabled",
        "Value": "false"
      },
      {
        "Key": "stickiness.type",
        "Value": "source_ip"
      },
      {
        "Key": "target_group_health.dns_failover.minimum_healthy_targets.count",
        "Value": "1"
      },
      {
        "Key": "target_group_health.dns_failover.minimum_healthy_targets.percentage",
        "Value": "off"
      },
      {
        "Key": "target_group_health.unhealthy_state_routing.minimum_healthy_targets.count",
        "Value": "1"
      },
      {
        "Key": "target_group_health.unhealthy_state_routing.minimum_healthy_targets.percentage",
        "Value": "off"
      },
      {
        "Key": "target_health_state.unhealthy.connection_termination.enabled",
        "Value": "true"
      },
      {
        "Key": "target_health_state.unhealthy.draining_interval_seconds",
        "Value": "0"
      }
    ],
    "healthCheck": [
      "TCP",
      "traffic-port",
      null,
      30,
      10,
      5,
      2,
      null
    ]
  },
  "tls-https": {
    "attributes": [
      {
        "Key": "deregistration_delay.connection_termination.enabled",
        "Value": "false"
      },
      {
        "Key": "deregistration_delay.timeout_seconds",
        "Value": "300"
      },
      {
        "Key": "load_balancing.cross_zone.enabled",
        "Value": "use_load_balancer_configuration"
      },
      {
        "Key": "preserve_client_ip.enabled",
        "Value": "true"
      },
      {
        "Key": "proxy_protocol_v2.enabled",
        "Value": "false"
      },
      {
        "Key": "stickiness.enabled",
        "Value": "false"
      },
      {
        "Key": "stickiness.type",
        "Value": "source_ip"
      },
      {
        "Key": "target_group_health.dns_failover.minimum_healthy_targets.count",
        "Value": "1"
      },
      {
        "Key": "target_group_health.dns_failover.minimum_healthy_targets.percentage",
        "Value": "off"
      },
      {
        "Key": "target_group_health.unhealthy_state_routing.minimum_healthy_targets.count",
        "Value": "1"
      },
      {
        "Key": "target_group_health.unhealthy_state_routing.minimum_healthy_targets.percentage",
        "Value": "off"
      },
      {
        "Key": "target_health_state.unhealthy.connection_termination.enabled",
        "Value": "true"
      },
      {
        "Key": "target_health_state.unhealthy.draining_interval_seconds",
        "Value": "0"
      }
    ],
    "healthCheck": [
      "HTTPS",
      "traffic-port",
      "/",
      30,
      10,
      5,
      2,
      {
        "HttpCode": "200-399"
      }
    ]
  },
  "udp": {
    "attributes": [
      {
        "Key": "deregistration_delay.connection_termination.enabled",
        "Value": "true"
      },
      {
        "Key": "deregistration_delay.timeout_seconds",
        "Value": "300"
      },
      {
        "Key": "load_balancing.cross_zone.enabled",
        "Value": "use_load_balancer_configuration"
      },
      {
        "Key": "preserve_client_ip.enabled",
        "Value": "true"
      },
      {
        "Key": "proxy_protocol_v2.enabled",
        "Value": "false"
      },
      {
        "Key": "stickiness.enabled",
        "Value": "false"
      },
      {
        "Key": "stickiness.type",
        "Value": "source_ip"
      },
      {
        "Key": "target_group_health.dns_failover.minimum_healthy_targets.count",
        "Value": "1"
      },
      {
        "Key": "target_group_health.dns_failover.minimum_healthy_targets.percentage",
        "Value": "off"
      },
      {
        "Key": "target_group_health.unhealthy_state_routing.minimum_healthy_targets.count",
        "Value": "1"
      },
      {
        "Key": "target_group_health.unhealthy_state_routing.minimum_healthy_targets.percentage",
        "Value": "off"
      },
      {
        "Key": "target_health_state.unhealthy.connection_termination.enabled",
        "Value": "true"
      },
      {
        "Key": "target_health_state.unhealthy.draining_interval_seconds",
        "Value": "0"
      }
    ],
    "healthCheck": [
      "TCP",
      "traffic-port",
      null,
      30,
      10,
      5,
      2,
      null
    ]
  }
}