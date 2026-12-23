{
  "LifecycleHooks": [
    {
      "AutoScalingGroupName": "asg-it-hooks",
      "DefaultResult": "ABANDON",
      "GlobalTimeout": 6000,
      "HeartbeatTimeout": 60,
      "LifecycleHookName": "launch",
      "LifecycleTransition": "autoscaling:EC2_INSTANCE_LAUNCHING",
      "NotificationMetadata": "metadata",
      "NotificationTargetARN": "arn:aws:sqs:us-east-1:000000000000:asg-it-hooks",
      "RoleARN": "arn:aws:iam::000000000000:role/asg"
    },
    {
      "AutoScalingGroupName": "asg-it-hooks",
      "DefaultResult": "CONTINUE",
      "GlobalTimeout": 172800,
      "HeartbeatTimeout": 3600,
      "LifecycleHookName": "terminate",
      "LifecycleTransition": "autoscaling:EC2_INSTANCE_TERMINATING",
      "NotificationMetadata": null,
      "NotificationTargetARN": null,
      "RoleARN": null
    }
  ],
  "ResultMetadata": {}
}