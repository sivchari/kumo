{
  "InstanceRefreshes": [
    {
      "AutoScalingGroupName": "asg-it-refresh-cancel",
      "DesiredConfiguration": {
        "LaunchTemplate": {
          "LaunchTemplateId": "lt-d79dda900b5c11359",
          "LaunchTemplateName": "asg-it-refresh-cancel",
          "Version": "2"
        },
        "MixedInstancesPolicy": null
      },
      "EndTime": "2026-12-24T06:17:15.056Z",
      "InstanceRefreshId": "451d16e8-fc07-4294-ad4c-764bb2a4e1d9",
      "InstancesToUpdate": 1,
      "PercentageComplete": 50,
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
      "StartTime": "2026-12-24T06:17:15.053Z",
      "Status": "Cancelled",
      "StatusReason": null,
      "Strategy": "Rolling"
    }
  ],
  "NextToken": null,
  "ResultMetadata": {}
}