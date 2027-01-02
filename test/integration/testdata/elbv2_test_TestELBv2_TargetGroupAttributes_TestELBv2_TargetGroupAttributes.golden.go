{
  "1 default": [
    "deregistration_delay.timeout_seconds=300",
    "load_balancing.algorithm.type=round_robin",
    "proxy_protocol_v2.enabled=false",
    "slow_start.duration_seconds=0",
    "stickiness.enabled=false",
    "stickiness.lb_cookie.duration_seconds=86400",
    "stickiness.type=lb_cookie"
  ],
  "2 read back": [
    "deregistration_delay.timeout_seconds=60",
    "load_balancing.algorithm.type=round_robin",
    "proxy_protocol_v2.enabled=false",
    "slow_start.duration_seconds=0",
    "stickiness.enabled=true",
    "stickiness.lb_cookie.duration_seconds=86400",
    "stickiness.type=lb_cookie"
  ]
}