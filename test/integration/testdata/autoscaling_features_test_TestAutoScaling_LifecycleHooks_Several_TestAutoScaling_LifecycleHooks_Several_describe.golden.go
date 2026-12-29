{
  "LifecycleHooks": [
    {
      "AutoScalingGroupName": "asg-it-several-hooks",
      "DefaultResult": "ABANDON",
      "GlobalTimeout": 60000,
      "HeartbeatTimeout": 600,
      "LifecycleHookName": "first",
      "LifecycleTransition": "autoscaling:EC2_INSTANCE_LAUNCHING",
      "NotificationMetadata": null,
      "NotificationTargetARN": "arn:aws:sqs:us-east-1:000000000000:asg-it-several-hooks",
      "RoleARN": "arn:aws:iam::000000000000:role/asg"
    },
    {
      "AutoScalingGroupName": "asg-it-several-hooks",
      "DefaultResult": "ABANDON",
      "GlobalTimeout": 172800,
      "HeartbeatTimeout": 3600,
      "LifecycleHookName": "second",
      "LifecycleTransition": "autoscaling:EC2_INSTANCE_LAUNCHING",
      "NotificationMetadata": null,
      "NotificationTargetARN": null,
      "RoleARN": null
    }
  ],
  "ResultMetadata": {}
}