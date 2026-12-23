{
  "Activities": [
    {
      "ActivityId": "4ca9e8c2-f709-49ce-b169-753a37961d10",
      "AutoScalingGroupName": "asg-it-pending-leave",
      "Cause": "At * instance i-* was taken out of service in response to a user request.",
      "StartTime": "2026-12-23T07:50:30.803Z",
      "StatusCode": "Successful",
      "AutoScalingGroupARN": "arn:aws:autoscaling:us-east-1:000000000000:autoScalingGroup:808561ca-03fc-467a-83f8-69d87890e5ce:autoScalingGroupName/asg-it-pending-leave",
      "AutoScalingGroupState": null,
      "Description": "Terminating EC2 instance: i-6aab001b5f83573f1",
      "Details": "{\"Availability Zone\":\"us-east-1a\"}",
      "EndTime": "2026-12-23T07:50:30.803Z",
      "Progress": 100,
      "StatusMessage": null
    },
    {
      "ActivityId": "1f1b5e63-63b5-4e12-9fab-513acf3ca08e",
      "AutoScalingGroupName": "asg-it-pending-leave",
      "Cause": "At * a user request explicitly set group desired capacity changing the desired capacity from 0 to 1.",
      "StartTime": "2026-12-23T07:50:30.802Z",
      "StatusCode": "Cancelled",
      "AutoScalingGroupARN": "arn:aws:autoscaling:us-east-1:000000000000:autoScalingGroup:808561ca-03fc-467a-83f8-69d87890e5ce:autoScalingGroupName/asg-it-pending-leave",
      "AutoScalingGroupState": null,
      "Description": "Launching a new EC2 instance: i-6aab001b5f83573f1",
      "Details": "{\"Availability Zone\":\"us-east-1a\"}",
      "EndTime": "2026-12-23T07:50:30.803Z",
      "Progress": 100,
      "StatusMessage": null
    }
  ],
  "NextToken": null,
  "ResultMetadata": {}
}