{
  "delete_vpc_with_endpoint": {
    "Code": "DependencyViolation",
    "Message": "The vpc has dependencies and cannot be deleted"
  },
  "gateway_of_another_region": {
    "Code": "InvalidServiceName",
    "Message": "The Vpc Endpoint Service 'com.amazonaws.eu-west-1.s3' does not exist"
  },
  "gateway_with_service_region": {
    "Code": "InvalidParameter",
    "Message": "A gateway endpoint reaches the services of its own region only"
  },
  "interface_of_another_region": {
    "Code": "InvalidServiceName",
    "Message": "The Vpc Endpoint Service 'com.amazonaws.eu-west-1.ssm' does not exist"
  },
  "invalid_policy": {
    "Code": "InvalidPolicyDocument",
    "Message": "The policy document is not valid JSON"
  },
  "modify_unknown_endpoint": {
    "Code": "InvalidVpcEndpointId.NotFound",
    "Message": "The Vpc Endpoint Id 'vpce-0000000000000000f' does not exist"
  },
  "unknown_prefix_list": {
    "Code": "InvalidPrefixListID.NotFound",
    "Message": "The prefix list ID 'pl-0000000000000000f' does not exist"
  },
  "unknown_route_table": {
    "Code": "InvalidRouteTableID.NotFound",
    "Message": "The routeTable ID 'rtb-0000000000000000f' does not exist"
  },
  "unknown_service": {
    "Code": "InvalidServiceName",
    "Message": "The Vpc Endpoint Service 'com.amazonaws.us-east-1.nothing' does not exist"
  },
  "unknown_vpc": {
    "Code": "InvalidVpcID.NotFound",
    "Message": "The vpc ID 'vpc-0000000000000000f' does not exist"
  },
  "unsupported_type": {
    "Code": "InvalidVpcEndpointType",
    "Message": "kumo supports Gateway and Interface endpoints, not 'GatewayLoadBalancer'"
  }
}