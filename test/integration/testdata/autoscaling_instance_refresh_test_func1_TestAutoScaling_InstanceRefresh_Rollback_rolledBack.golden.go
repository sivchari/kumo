{
  "InstanceRefreshes": [
    {
      "AutoScalingGroupName": "asg-it-refresh-rollback",
      "DesiredConfiguration": {
        "LaunchTemplate": {
          "LaunchTemplateId": "lt-63c4a2a07bae0c642",
          "LaunchTemplateName": "asg-it-refresh-rollback",
          "Version": "2"
        },
        "MixedInstancesPolicy": null
      },
      "EndTime": "2026-12-29T00:55:48.452Z",
      "InstanceRefreshId": "c27dceae-19a5-4ca1-bad6-80c45d267f84",
      "InstancesToUpdate": 1,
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
      "RollbackDetails": {
        "InstancesToUpdateOnRollback": 1,
        "PercentageCompleteOnRollback": 0,
        "ProgressDetailsOnRollback": null,
        "RollbackReason": "A user requested the rollback.",
        "RollbackStartTime": "2026-12-29T00:55:48.445Z"
      },
      "StartTime": "2026-12-29T00:55:48.444Z",
      "Status": "RollbackSuccessful",
      "StatusReason": null,
      "Strategy": "Rolling"
    }
  ],
  "NextToken": "YXV0b3NjYWxpbmctb2Zmc2V0OjE",
  "ResultMetadata": {}
}