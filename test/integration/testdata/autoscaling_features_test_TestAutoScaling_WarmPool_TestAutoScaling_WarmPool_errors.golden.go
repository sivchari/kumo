[
  {
    "Name": "noWarmPool",
    "Code": "ValidationError",
    "Message": "No warm pool found for Auto Scaling group asg-it-warm"
  },
  {
    "Name": "hibernated",
    "Code": "ValidationError",
    "Message": "PoolState Hibernated is not supported: kumo's EC2 cannot hibernate instances"
  },
  {
    "Name": "unknownGroup",
    "Code": "ValidationError",
    "Message": "AutoScalingGroup name not found - AutoScalingGroup: asg-it-warm-missing not found"
  },
  {
    "Name": "mixedPolicyWithWarmPool",
    "Code": "ValidationError",
    "Message": "Warm pools don't support Spot Instances within mixed instance groups. The mixed instances policy must be configured for On-Demand Instances only."
  }
]