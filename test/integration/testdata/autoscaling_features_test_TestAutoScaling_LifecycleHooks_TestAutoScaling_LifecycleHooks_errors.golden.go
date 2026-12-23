[
  {
    "Name": "completedAlready",
    "Code": "ValidationError",
    "Message": "No active Lifecycle Action found with instance ID i-*"
  },
  {
    "Name": "heartbeatWithoutAction",
    "Code": "ValidationError",
    "Message": "No active Lifecycle Action found with token *"
  },
  {
    "Name": "deleteUnknownHook",
    "Code": "ValidationError",
    "Message": "No Lifecycle Hook found with name terminate"
  },
  {
    "Name": "badTransition",
    "Code": "ValidationError",
    "Message": "LifecycleTransition must be autoscaling:EC2_INSTANCE_LAUNCHING or autoscaling:EC2_INSTANCE_TERMINATING"
  },
  {
    "Name": "badTarget",
    "Code": "ValidationError",
    "Message": "Unable to publish test message to notification target arn:aws:sqs:us-east-1:000000000000:asg-it-missing. Please check your target and role configuration and try again."
  },
  {
    "Name": "unknownGroup",
    "Code": "ValidationError",
    "Message": "AutoScalingGroup name not found - AutoScalingGroup: asg-it-hooks-missing not found"
  }
]