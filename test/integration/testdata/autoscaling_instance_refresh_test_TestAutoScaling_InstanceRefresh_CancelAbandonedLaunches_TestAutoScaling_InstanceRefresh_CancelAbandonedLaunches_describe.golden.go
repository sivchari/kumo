{
  "InstanceRefreshes": [
    {
      "AutoScalingGroupName": "asg-it-refresh-cancel-abandon",
      "DesiredConfiguration": {
        "LaunchTemplate": {
          "LaunchTemplateId": "lt-ca59eaf554dfe648a",
          "LaunchTemplateName": "asg-it-refresh-cancel-abandon",
          "Version": "2"
        },
        "MixedInstancesPolicy": null
      },
      "EndTime": "2026-12-25T08:06:21.954Z",
      "InstanceRefreshId": "72fdfdbf-9b80-413e-9763-fc2a157907b3",
      "InstancesToUpdate": 2,
      "PercentageComplete": 0,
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
      "StartTime": "2026-12-25T08:06:21.952Z",
      "Status": "Cancelled",
      "StatusReason": "An instance was abandoned by a lifecycle action.",
      "Strategy": "Rolling"
    }
  ],
  "NextToken": null,
  "ResultMetadata": {}
}