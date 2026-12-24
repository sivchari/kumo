{
  "InstanceRefreshes": [
    {
      "AutoScalingGroupName": "asg-it-refresh-success",
      "DesiredConfiguration": {
        "LaunchTemplate": {
          "LaunchTemplateId": "lt-61f25f29d337abc54",
          "LaunchTemplateName": "asg-it-refresh-success",
          "Version": "2"
        },
        "MixedInstancesPolicy": null
      },
      "EndTime": "2026-12-24T06:17:15.044Z",
      "InstanceRefreshId": "fb16c748-9011-4777-b180-aec47bd43faf",
      "InstancesToUpdate": 0,
      "PercentageComplete": 100,
      "Preferences": {
        "AlarmSpecification": null,
        "AutoRollback": false,
        "BakeTime": null,
        "CheckpointDelay": null,
        "CheckpointPercentages": null,
        "InstanceWarmup": 0,
        "MaxHealthyPercentage": null,
        "MinHealthyPercentage": 50,
        "ScaleInProtectedInstances": "Wait",
        "SkipMatching": false,
        "StandbyInstances": "Wait"
      },
      "ProgressDetails": null,
      "RollbackDetails": null,
      "StartTime": "2026-12-24T06:17:15.044Z",
      "Status": "Successful",
      "StatusReason": null,
      "Strategy": "Rolling"
    }
  ],
  "NextToken": null,
  "ResultMetadata": {}
}