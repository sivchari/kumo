{
  "defaultRule_by_arn": [
    1,
    true
  ],
  "listeners_of_missing_loadBalancer": {
    "Code": "LoadBalancerNotFound",
    "Message": "Load balancer 'arn:aws:elasticloadbalancing:us-east-1:000000000000:loadbalancer/app/zz-missing/0' not found"
  },
  "listeners_without_selector": {
    "Code": "ValidationError",
    "Message": "You must specify either a load balancer or one or more listeners"
  },
  "loadBalancer_arn": {
    "Code": "LoadBalancerNotFound",
    "Message": "Load balancer 'arn:aws:elasticloadbalancing:us-east-1:000000000000:loadbalancer/app/zz-missing/0' not found"
  },
  "loadBalancer_name": {
    "Code": "LoadBalancerNotFound",
    "Message": "Load balancer 'zz-missing' not found"
  },
  "marker_broken": {
    "Code": "ValidationError",
    "Message": "Invalid Marker"
  },
  "marker_of_another_action": {
    "Code": "ValidationError",
    "Message": "Invalid Marker"
  },
  "marker_of_another_load_balancer": {
    "Code": "ValidationError",
    "Message": "Invalid Marker"
  },
  "pageSize_over": {
    "Code": "ValidationError",
    "Message": "PageSize must be between 1 and 400, got '401'"
  },
  "pageSize_zero": {
    "Code": "ValidationError",
    "Message": "PageSize must be between 1 and 400, got '0'"
  },
  "rule_arn": {
    "Code": "RuleNotFound",
    "Message": "Rule 'arn:aws:elasticloadbalancing:us-east-1:000000000000:listener-rule/app/zz-missing/0/0/0' not found"
  },
  "rules_without_selector": {
    "Code": "ValidationError",
    "Message": "You must specify either a listener or rules"
  },
  "targetGroup_name": {
    "Code": "TargetGroupNotFound",
    "Message": "Target group 'zz-missing' not found"
  },
  "targetGroups_of_missing_loadBalancer": {
    "Code": "LoadBalancerNotFound",
    "Message": "Load balancer 'arn:aws:elasticloadbalancing:us-east-1:000000000000:loadbalancer/app/zz-missing/0' not found"
  }
}