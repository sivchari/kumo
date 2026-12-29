[
  {
    "Name": "emptyName",
    "Code": "ValidationError",
    "Message": "The request must contain the parameter AutoScalingGroupName"
  },
  {
    "Name": "colonInName",
    "Code": "ValidationError",
    "Message": "AutoScalingGroupName must be at most 255 characters without a colon"
  },
  {
    "Name": "unknownZone",
    "Code": "ValidationError",
    "Message": "Invalid Availability Zone: us-east-1z"
  },
  {
    "Name": "subnetOutsideZones",
    "Code": "ValidationError",
    "Message": "The availability zone of subnet subnet-* is not among the AvailabilityZones of the request"
  },
  {
    "Name": "unknownTargetGroup",
    "Code": "ValidationError",
    "Message": "Provided Target Groups may not be valid. Please ensure they exist and try again."
  },
  {
    "Name": "unknownTerminationPolicy",
    "Code": "ValidationError",
    "Message": "TerminationPolicies: Largest is not supported, use one of AllocationStrategy, ClosestToNextInstanceHour, Default, NewestInstance, OldestInstance, OldestLaunchConfiguration, OldestLaunchTemplate"
  },
  {
    "Name": "shortLifetime",
    "Code": "ValidationError",
    "Message": "MaxInstanceLifetime must be 0 or at least 86400"
  },
  {
    "Name": "unknownDeletionProtection",
    "Code": "ValidationError",
    "Message": "Invalid DeletionProtection: always"
  },
  {
    "Name": "capacityInVCPUs",
    "Code": "ValidationError",
    "Message": "DesiredCapacityType vcpu requires InstanceRequirements, which kumo does not support"
  },
  {
    "Name": "instanceLifecyclePolicy",
    "Code": "ValidationError",
    "Message": "InstanceLifecyclePolicy is not supported by kumo"
  },
  {
    "Name": "hookTargetMissing",
    "Code": "ValidationError",
    "Message": "Unable to publish test message to notification target arn:aws:sqs:us-east-1:000000000000:asg-it-missing. Please check your target and role configuration and try again."
  },
  {
    "Name": "userDataNotBase64",
    "Code": "ValidationError",
    "Message": "UserData must be base64 encoded"
  },
  {
    "Name": "userDataTooLarge",
    "Code": "ValidationError",
    "Message": "UserData is limited to 16384 bytes"
  },
  {
    "Name": "hookName",
    "Code": "ValidationError",
    "Message": "Invalid LifecycleHookName: a hook"
  },
  {
    "Name": "heartbeatTooShort",
    "Code": "ValidationError",
    "Message": "HeartbeatTimeout must be between 30 and 7200"
  },
  {
    "Name": "hookTargetOfAnotherService",
    "Code": "ValidationError",
    "Message": "kumo supports only SNS topics and SQS queues as notification targets"
  },
  {
    "Name": "endBeforeStart",
    "Code": "ValidationError",
    "Message": "EndTime must be after StartTime"
  },
  {
    "Name": "minAboveMax",
    "Code": "ValidationError",
    "Message": "MinSize must not be greater than MaxSize"
  },
  {
    "Name": "tagKeyTooLong",
    "Code": "ValidationError",
    "Message": "A tag key holds at most 128 and a value at most 256 characters"
  },
  {
    "Name": "tooManyTags",
    "Code": "ValidationError",
    "Message": "A request holds at most 25 tags"
  },
  {
    "Name": "adjustmentOfStepPolicy",
    "Code": "ValidationError",
    "Message": "ScalingAdjustment and Cooldown are only valid for SimpleScaling"
  },
  {
    "Name": "cooldownOfStepPolicy",
    "Code": "ValidationError",
    "Message": "ScalingAdjustment and Cooldown are only valid for SimpleScaling"
  },
  {
    "Name": "notificationType",
    "Code": "ValidationError",
    "Message": "Invalid value: autoscaling:EC2_INSTANCE_NAP"
  },
  {
    "Name": "missingTopic",
    "Code": "ValidationError",
    "Message": "Unable to publish test message to notification target arn:aws:sns:us-east-1:000000000000:asg-it-rejected-missing. Please check your target and role configuration and try again."
  }
]