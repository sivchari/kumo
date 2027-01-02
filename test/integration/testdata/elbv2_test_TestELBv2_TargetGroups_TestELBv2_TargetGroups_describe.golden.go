[
  {
    "HealthCheckEnabled": true,
    "HealthCheckIntervalSeconds": 17,
    "HealthCheckPath": "/ready",
    "HealthCheckPort": "traffic-port",
    "HealthCheckProtocol": "HTTP",
    "HealthCheckTimeoutSeconds": 7,
    "HealthyThresholdCount": 4,
    "IpAddressType": "ipv4",
    "LoadBalancerArns": [],
    "Matcher": {
      "GrpcCode": null,
      "HttpCode": "200-299"
    },
    "Port": 8443,
    "Protocol": "HTTPS",
    "ProtocolVersion": "HTTP1",
    "TargetControlPort": null,
    "TargetGroupArn": "elb-tg-custom arn",
    "TargetGroupName": "elb-tg-custom",
    "TargetType": "ip",
    "UnhealthyThresholdCount": 6,
    "VpcId": "vpc-custom"
  },
  {
    "HealthCheckEnabled": true,
    "HealthCheckIntervalSeconds": 30,
    "HealthCheckPath": "/",
    "HealthCheckPort": "traffic-port",
    "HealthCheckProtocol": "HTTP",
    "HealthCheckTimeoutSeconds": 5,
    "HealthyThresholdCount": 5,
    "IpAddressType": "ipv4",
    "LoadBalancerArns": [],
    "Matcher": {
      "GrpcCode": null,
      "HttpCode": "200"
    },
    "Port": 80,
    "Protocol": "HTTP",
    "ProtocolVersion": "HTTP1",
    "TargetControlPort": null,
    "TargetGroupArn": "elb-tg-http arn",
    "TargetGroupName": "elb-tg-http",
    "TargetType": "instance",
    "UnhealthyThresholdCount": 2,
    "VpcId": "vpc-12345678"
  },
  {
    "HealthCheckEnabled": true,
    "HealthCheckIntervalSeconds": 30,
    "HealthCheckPath": "/",
    "HealthCheckPort": "traffic-port",
    "HealthCheckProtocol": "HTTPS",
    "HealthCheckTimeoutSeconds": 5,
    "HealthyThresholdCount": 5,
    "IpAddressType": "ipv4",
    "LoadBalancerArns": [],
    "Matcher": {
      "GrpcCode": null,
      "HttpCode": "200"
    },
    "Port": 443,
    "Protocol": "HTTPS",
    "ProtocolVersion": "HTTP1",
    "TargetControlPort": null,
    "TargetGroupArn": "elb-tg-https arn",
    "TargetGroupName": "elb-tg-https",
    "TargetType": "instance",
    "UnhealthyThresholdCount": 2,
    "VpcId": "vpc-12345678"
  }
]