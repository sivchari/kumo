{
  "afterDelete": null,
  "created": {
    "JobQueueArn": "arn:aws:batch:us-east-1:000000000000:job-queue/batch-jq-full",
    "JobQueueName": "batch-jq-full",
    "ResultMetadata": {}
  },
  "described": [
    {
      "ComputeEnvironmentOrder": [
        {
          "ComputeEnvironment": "arn:aws:batch:us-east-1:000000000000:compute-environment/batch-jq-environment",
          "Order": 2
        }
      ],
      "JobQueueArn": "arn:aws:batch:us-east-1:000000000000:job-queue/batch-jq-full",
      "JobQueueName": "batch-jq-full",
      "Priority": 5,
      "State": "DISABLED",
      "JobQueueType": "",
      "JobStateTimeLimitActions": [
        {
          "Action": "CANCEL",
          "MaxTimeSeconds": 600,
          "Reason": "MISCONFIGURATION:JOB_RESOURCE_REQUIREMENT",
          "State": "RUNNABLE"
        }
      ],
      "SchedulingPolicyArn": "arn:aws:batch:us-east-1:000000000000:scheduling-policy/fair",
      "ServiceEnvironmentOrder": null,
      "Status": "VALID",
      "StatusReason": null,
      "Tags": {
        "team": "data"
      }
    },
    {
      "ComputeEnvironmentOrder": [
        {
          "ComputeEnvironment": "arn:aws:batch:us-east-1:000000000000:compute-environment/batch-jq-environment",
          "Order": 2
        }
      ],
      "JobQueueArn": "arn:aws:batch:us-east-1:000000000000:job-queue/batch-jq-plain",
      "JobQueueName": "batch-jq-plain",
      "Priority": 1,
      "State": "ENABLED",
      "JobQueueType": "",
      "JobStateTimeLimitActions": null,
      "SchedulingPolicyArn": null,
      "ServiceEnvironmentOrder": null,
      "Status": "VALID",
      "StatusReason": null,
      "Tags": null
    }
  ],
  "duplicate": {
    "Status": 400,
    "Code": "ClientException",
    "Message": "Job queue batch-jq-plain already exists"
  },
  "filtered": [
    {
      "ComputeEnvironmentOrder": [
        {
          "ComputeEnvironment": "arn:aws:batch:us-east-1:000000000000:compute-environment/batch-jq-environment",
          "Order": 2
        }
      ],
      "JobQueueArn": "arn:aws:batch:us-east-1:000000000000:job-queue/batch-jq-plain",
      "JobQueueName": "batch-jq-plain",
      "Priority": 1,
      "State": "ENABLED",
      "JobQueueType": "",
      "JobStateTimeLimitActions": null,
      "SchedulingPolicyArn": null,
      "ServiceEnvironmentOrder": null,
      "Status": "VALID",
      "StatusReason": null,
      "Tags": null
    }
  ],
  "missing": {
    "Status": 400,
    "Code": "ClientException",
    "Message": "Job queue batch-jq-full not found"
  },
  "noEnvironment": {
    "Status": 400,
    "Code": "ClientException",
    "Message": "computeEnvironmentOrder is required"
  },
  "unnamed": {
    "Status": 400,
    "Code": "ClientException",
    "Message": "jobQueueName is required"
  }
}