[
  {
    "Name": "startUnknownGroup",
    "Code": "ValidationError",
    "Message": "AutoScalingGroup name not found - AutoScalingGroup: asg-it-refresh-errors-missing not found"
  },
  {
    "Name": "replaceRootVolume",
    "Code": "ValidationError",
    "Message": "Strategy ReplaceRootVolume is not supported by kumo, use Rolling"
  },
  {
    "Name": "rollbackWithoutDesiredConfiguration",
    "Code": "ValidationError",
    "Message": "The AutoRollback parameter cannot be set to true when the DesiredConfiguration parameter is empty"
  },
  {
    "Name": "rollbackOfLatestVersion",
    "Code": "ValidationError",
    "Message": "AutoRollback is not supported when the Auto Scaling group uses the $Latest or $Default version of its launch template"
  },
  {
    "Name": "rollbackOfDefaultVersion",
    "Code": "ValidationError",
    "Message": "AutoRollback is not supported when the Auto Scaling group uses the $Latest or $Default version of its launch template"
  },
  {
    "Name": "mergedPercentages",
    "Code": "ValidationError",
    "Message": "MaxHealthyPercentage must be 100 to 200, at most 100 above MinHealthyPercentage"
  },
  {
    "Name": "rollbackToParameterImage",
    "Code": "ValidationError",
    "Message": "AutoRollback is not supported when the launch template of the Auto Scaling group uses a Systems Manager parameter for ImageId"
  },
  {
    "Name": "skipMatchingLaunchConfiguration",
    "Code": "ValidationError",
    "Message": "SkipMatching requires a launch template"
  },
  {
    "Name": "checkpoints",
    "Code": "ValidationError",
    "Message": "Checkpoints are not supported by kumo"
  },
  {
    "Name": "bakeTime",
    "Code": "ValidationError",
    "Message": "BakeTime is not supported by kumo"
  },
  {
    "Name": "alarms",
    "Code": "ValidationError",
    "Message": "AlarmSpecification is not supported by kumo"
  },
  {
    "Name": "negativeWarmup",
    "Code": "ValidationError",
    "Message": "InstanceWarmup must not be negative"
  },
  {
    "Name": "minHealthyOutOfRange",
    "Code": "ValidationError",
    "Message": "MinHealthyPercentage must be 0 to 100"
  },
  {
    "Name": "maxHealthyOutOfRange",
    "Code": "ValidationError",
    "Message": "MaxHealthyPercentage must be 100 to 200, at most 100 above MinHealthyPercentage"
  },
  {
    "Name": "maxHealthyWithoutMin",
    "Code": "ValidationError",
    "Message": "MaxHealthyPercentage requires MinHealthyPercentage"
  },
  {
    "Name": "protectedInstances",
    "Code": "ValidationError",
    "Message": "Invalid ScaleInProtectedInstances: Delete"
  },
  {
    "Name": "standbyInstances",
    "Code": "ValidationError",
    "Message": "Invalid StandbyInstances: Delete"
  },
  {
    "Name": "unknownTemplate",
    "Code": "ValidationError",
    "Message": "You must use a valid fully-formed launch template. The specified launch template, with template name asg-it-refresh-errors-missing, does not exist."
  },
  {
    "Name": "cancelNothing",
    "Code": "ActiveInstanceRefreshNotFound",
    "Message": "No in progress or pending Instance Refresh found for Auto Scaling group asg-it-refresh-errors"
  },
  {
    "Name": "cancelUnknownGroup",
    "Code": "ValidationError",
    "Message": "AutoScalingGroup name not found - AutoScalingGroup: asg-it-refresh-errors-missing not found"
  },
  {
    "Name": "describeUnknownGroup",
    "Code": "ValidationError",
    "Message": "AutoScalingGroup name not found - AutoScalingGroup: asg-it-refresh-errors-missing not found"
  },
  {
    "Name": "invalidNextToken",
    "Code": "InvalidNextToken",
    "Message": "The NextToken value is not valid."
  }
]