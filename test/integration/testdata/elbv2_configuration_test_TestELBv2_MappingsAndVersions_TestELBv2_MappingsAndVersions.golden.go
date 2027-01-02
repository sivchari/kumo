{
  "versions-code": {
    "healthCheckPath": "/AWS.ALB/healthcheck",
    "ipAddressType": "ipv4",
    "matcher": {
      "GrpcCode": "0-99"
    },
    "protocolVersion": "GRPC"
  },
  "versions-grpc": {
    "healthCheckPath": "/AWS.ALB/healthcheck",
    "ipAddressType": "ipv6",
    "matcher": {
      "GrpcCode": "12"
    },
    "protocolVersion": "GRPC"
  },
  "versions-plain": {
    "healthCheckPath": "/",
    "ipAddressType": "ipv4",
    "matcher": {
      "HttpCode": "200"
    },
    "protocolVersion": "HTTP1"
  },
  "zones": [
    {
      "LoadBalancerAddresses": [
        {
          "AllocationId": "eipalloc-one"
        }
      ],
      "SubnetId": "subnet-one",
      "ZoneName": "us-east-1a"
    },
    {
      "LoadBalancerAddresses": [
        {
          "PrivateIPv4Address": "10.0.2.10"
        }
      ],
      "SubnetId": "subnet-two",
      "ZoneName": "us-east-1b"
    }
  ]
}