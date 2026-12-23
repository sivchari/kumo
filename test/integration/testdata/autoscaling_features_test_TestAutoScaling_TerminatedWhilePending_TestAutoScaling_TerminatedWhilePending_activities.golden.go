{
  "Activities": [
    {
      "ActivityId": "9ca75971-4a78-497d-a413-af42d0f6d8e4",
      "AutoScalingGroupName": "asg-it-pending-leave",
      "Cause": "At 2026-12-23T07:48:15Z instance i-9e04adca14454ad9f was taken out of service in response to a user request.",
      "StartTime": "2026-12-23T07:48:15.836Z",
      "StatusCode": "Successful",
      "AutoScalingGroupARN": "arn:aws:autoscaling:us-east-1:000000000000:autoScalingGroup:bf22fdd9-0fc3-4e6a-8a37-5d33160c2368:autoScalingGroupName/asg-it-pending-leave",
      "AutoScalingGroupState": null,
      "Description": "Terminating EC2 instance: i-9e04adca14454ad9f",
      "Details": "{\"Availability Zone\":\"us-east-1a\"}",
      "EndTime": "2026-12-23T07:48:15.836Z",
      "Progress": 100,
      "StatusMessage": null
    },
    {
      "ActivityId": "3f630be0-01d6-4234-b907-4bfaa043b118",
      "AutoScalingGroupName": "asg-it-pending-leave",
      "Cause": "At 2026-12-23T07:48:15Z a user request explicitly set group desired capacity changing the desired capacity from 0 to 1.",
      "StartTime": "2026-12-23T07:48:15.835Z",
      "StatusCode": "Cancelled",
      "AutoScalingGroupARN": "arn:aws:autoscaling:us-east-1:000000000000:autoScalingGroup:bf22fdd9-0fc3-4e6a-8a37-5d33160c2368:autoScalingGroupName/asg-it-pending-leave",
      "AutoScalingGroupState": null,
      "Description": "Launching a new EC2 instance: i-9e04adca14454ad9f",
      "Details": "{\"Availability Zone\":\"us-east-1a\"}",
      "EndTime": "2026-12-23T07:48:15.836Z",
      "Progress": 100,
      "StatusMessage": null
    }
  ],
  "NextToken": null,
  "ResultMetadata": {}
}