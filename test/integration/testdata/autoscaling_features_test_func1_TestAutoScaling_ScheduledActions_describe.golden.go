{
  "NextToken": null,
  "ScheduledUpdateGroupActions": [
    {
      "AutoScalingGroupName": "asg-it-schedule",
      "DesiredCapacity": 1,
      "EndTime": "2099-02-01T00:00:00Z",
      "MaxSize": 2,
      "MinSize": 1,
      "Recurrence": "0 9 * * *",
      "ScheduledActionARN": "arn:aws:autoscaling:us-east-1:000000000000:scheduledUpdateGroupAction:039224e9-b228-4770-9349-080ceba0e588:autoScalingGroupName/asg-it-schedule:scheduledActionName/morning",
      "ScheduledActionName": "morning",
      "StartTime": "2099-01-01T00:00:00Z",
      "Time": "2099-01-01T00:00:00Z",
      "TimeZone": "Asia/Tokyo"
    },
    {
      "AutoScalingGroupName": "asg-it-schedule",
      "DesiredCapacity": 0,
      "EndTime": null,
      "MaxSize": null,
      "MinSize": null,
      "Recurrence": "0 21 * * *",
      "ScheduledActionARN": "arn:aws:autoscaling:us-east-1:000000000000:scheduledUpdateGroupAction:b4173ac2-2059-495f-be75-80f96036ddf2:autoScalingGroupName/asg-it-schedule:scheduledActionName/night",
      "ScheduledActionName": "night",
      "StartTime": null,
      "Time": null,
      "TimeZone": null
    }
  ],
  "ResultMetadata": {}
}