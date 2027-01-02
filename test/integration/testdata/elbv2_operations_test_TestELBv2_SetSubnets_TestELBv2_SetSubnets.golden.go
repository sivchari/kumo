{
  "after": [
    [
      {
        "LoadBalancerAddresses": [
          {
            "AllocationId": "eipalloc-two"
          }
        ],
        "SubnetId": "subnet-two",
        "ZoneName": "us-east-1a"
      },
      {
        "SubnetId": "subnet-three",
        "ZoneName": "us-east-1b"
      }
    ],
    "dualstack"
  ],
  "answered": [
    [
      {
        "LoadBalancerAddresses": [
          {
            "AllocationId": "eipalloc-two"
          }
        ],
        "SubnetId": "subnet-two",
        "ZoneName": "us-east-1a"
      },
      {
        "SubnetId": "subnet-three",
        "ZoneName": "us-east-1b"
      }
    ],
    "dualstack"
  ],
  "none": "ValidationError"
}