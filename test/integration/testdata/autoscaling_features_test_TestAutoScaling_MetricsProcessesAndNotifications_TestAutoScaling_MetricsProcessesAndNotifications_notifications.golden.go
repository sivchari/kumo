{
  "NotificationConfigurations": [
    {
      "AutoScalingGroupName": "asg-it-settings",
      "NotificationType": "autoscaling:EC2_INSTANCE_LAUNCH",
      "TopicARN": "arn:aws:sns:us-east-1:000000000000:asg-it-settings"
    },
    {
      "AutoScalingGroupName": "asg-it-settings",
      "NotificationType": "autoscaling:EC2_INSTANCE_TERMINATE",
      "TopicARN": "arn:aws:sns:us-east-1:000000000000:asg-it-settings"
    }
  ],
  "NextToken": null,
  "ResultMetadata": {}
}