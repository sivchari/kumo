{
  "answer": [
    "ingest",
    "arn:aws:batch:us-east-1:000000000000:job/job-2"
  ],
  "emptyDefinition": {
    "Status": 400,
    "Code": "ClientException",
    "Message": "jobDefinition is required"
  },
  "emptyName": {
    "Status": 400,
    "Code": "ClientException",
    "Message": "jobName is required"
  },
  "emptyQueue": {
    "Status": 400,
    "Code": "ClientException",
    "Message": "jobQueue is required"
  },
  "missingTerminate": {
    "Status": 400,
    "Code": "ClientException",
    "Message": "arn:aws:batch:us-east-1:000000000000:job/missing does not exist."
  },
  "noJobs": {
    "Status": 400,
    "Code": "ClientException",
    "Message": "jobs is required"
  },
  "noReason": {
    "Status": 400,
    "Code": "ClientException",
    "Message": "reason is required"
  },
  "submitted": [
    {
      "JobDefinition": "arn:aws:batch:us-east-1:000000000000:job-definition/definition:1",
      "JobId": "job-1",
      "JobName": "ingest",
      "JobQueue": "arn:aws:batch:us-east-1:000000000000:job-queue/batch-job-queue",
      "StartedAt": null,
      "Status": "SUBMITTED",
      "ArrayProperties": null,
      "Attempts": null,
      "ConsumableResourceProperties": null,
      "Container": null,
      "CreatedAt": 1,
      "DependsOn": null,
      "EcsProperties": null,
      "EksAttempts": null,
      "EksProperties": null,
      "IsCancelled": null,
      "IsTerminated": null,
      "JobArn": "arn:aws:batch:us-east-1:000000000000:job/job-1",
      "NodeDetails": null,
      "NodeProperties": null,
      "Parameters": null,
      "PlatformCapabilities": null,
      "PropagateTags": null,
      "RetryStrategy": null,
      "SchedulingPriority": null,
      "ShareIdentifier": null,
      "StatusReason": null,
      "StoppedAt": null,
      "Tags": null,
      "Timeout": null
    },
    {
      "JobDefinition": "arn:aws:batch:us-east-1:000000000000:job-definition/definition:1",
      "JobId": "job-2",
      "JobName": "ingest",
      "JobQueue": "arn:aws:batch:us-east-1:000000000000:job-queue/batch-job-queue",
      "StartedAt": null,
      "Status": "SUBMITTED",
      "ArrayProperties": null,
      "Attempts": null,
      "ConsumableResourceProperties": null,
      "Container": null,
      "CreatedAt": 1,
      "DependsOn": [
        {
          "JobId": "job-1",
          "Type": ""
        }
      ],
      "EcsProperties": null,
      "EksAttempts": null,
      "EksProperties": null,
      "IsCancelled": null,
      "IsTerminated": null,
      "JobArn": "arn:aws:batch:us-east-1:000000000000:job/job-2",
      "NodeDetails": null,
      "NodeProperties": null,
      "Parameters": {
        "input": "s3://bucket/key"
      },
      "PlatformCapabilities": null,
      "PropagateTags": true,
      "RetryStrategy": {
        "Attempts": 3,
        "EvaluateOnExit": [
          {
            "Action": "RETRY",
            "OnExitCode": "1*",
            "OnReason": null,
            "OnStatusReason": null
          }
        ]
      },
      "SchedulingPriority": 7,
      "ShareIdentifier": "share",
      "StatusReason": null,
      "StoppedAt": null,
      "Tags": {
        "team": "data"
      },
      "Timeout": {
        "AttemptDurationSeconds": 120
      }
    }
  ],
  "terminated": [
    {
      "JobDefinition": "arn:aws:batch:us-east-1:000000000000:job-definition/definition:1",
      "JobId": "job-1",
      "JobName": "ingest",
      "JobQueue": "arn:aws:batch:us-east-1:000000000000:job-queue/batch-job-queue",
      "StartedAt": null,
      "Status": "SUBMITTED",
      "ArrayProperties": null,
      "Attempts": null,
      "ConsumableResourceProperties": null,
      "Container": null,
      "CreatedAt": 1,
      "DependsOn": null,
      "EcsProperties": null,
      "EksAttempts": null,
      "EksProperties": null,
      "IsCancelled": null,
      "IsTerminated": null,
      "JobArn": "arn:aws:batch:us-east-1:000000000000:job/job-1",
      "NodeDetails": null,
      "NodeProperties": null,
      "Parameters": null,
      "PlatformCapabilities": null,
      "PropagateTags": null,
      "RetryStrategy": null,
      "SchedulingPriority": null,
      "ShareIdentifier": null,
      "StatusReason": null,
      "StoppedAt": null,
      "Tags": null,
      "Timeout": null
    },
    {
      "JobDefinition": "arn:aws:batch:us-east-1:000000000000:job-definition/definition:1",
      "JobId": "job-2",
      "JobName": "ingest",
      "JobQueue": "arn:aws:batch:us-east-1:000000000000:job-queue/batch-job-queue",
      "StartedAt": null,
      "Status": "FAILED",
      "ArrayProperties": null,
      "Attempts": null,
      "ConsumableResourceProperties": null,
      "Container": null,
      "CreatedAt": 1,
      "DependsOn": [
        {
          "JobId": "job-1",
          "Type": ""
        }
      ],
      "EcsProperties": null,
      "EksAttempts": null,
      "EksProperties": null,
      "IsCancelled": null,
      "IsTerminated": true,
      "JobArn": "arn:aws:batch:us-east-1:000000000000:job/job-2",
      "NodeDetails": null,
      "NodeProperties": null,
      "Parameters": {
        "input": "s3://bucket/key"
      },
      "PlatformCapabilities": null,
      "PropagateTags": true,
      "RetryStrategy": {
        "Attempts": 3,
        "EvaluateOnExit": [
          {
            "Action": "RETRY",
            "OnExitCode": "1*",
            "OnReason": null,
            "OnStatusReason": null
          }
        ]
      },
      "SchedulingPriority": 7,
      "ShareIdentifier": "share",
      "StatusReason": "no longer needed",
      "StoppedAt": 1,
      "Tags": {
        "team": "data"
      },
      "Timeout": {
        "AttemptDurationSeconds": 120
      }
    }
  ]
}