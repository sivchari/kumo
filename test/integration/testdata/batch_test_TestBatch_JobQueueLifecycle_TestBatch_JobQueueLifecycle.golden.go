{
  "addPolicy": {
    "Status": 400,
    "Code": "ClientException",
    "Message": "A job queue without a scheduling policy can't have one added"
  },
  "afterDelete": null,
  "afterRefusals": [
    {
      "ComputeEnvironmentOrder": [
        {
          "ComputeEnvironment": "arn:aws:batch:us-east-1:000000000000:compute-environment/batch-jq-environment",
          "Order": 2
        },
        {
          "ComputeEnvironment": "batch-jq-fargate",
          "Order": 1
        }
      ],
      "JobQueueArn": "arn:aws:batch:us-east-1:000000000000:job-queue/batch-jq-full",
      "JobQueueName": "batch-jq-full",
      "Priority": 0,
      "State": "ENABLED",
      "JobQueueType": "EKS",
      "JobStateTimeLimitActions": [
        {
          "Action": "TERMINATE",
          "MaxTimeSeconds": 86400,
          "Reason": "stuck",
          "State": "RUNNABLE"
        }
      ],
      "SchedulingPolicyArn": "arn:aws:batch:us-east-1:000000000000:scheduling-policy/other",
      "ServiceEnvironmentOrder": null,
      "Status": "VALID",
      "StatusReason": null,
      "Tags": {
        "team": "data"
      }
    }
  ],
  "afterUpdate": [
    {
      "ComputeEnvironmentOrder": [
        {
          "ComputeEnvironment": "arn:aws:batch:us-east-1:000000000000:compute-environment/batch-jq-environment",
          "Order": 2
        },
        {
          "ComputeEnvironment": "batch-jq-fargate",
          "Order": 1
        }
      ],
      "JobQueueArn": "arn:aws:batch:us-east-1:000000000000:job-queue/batch-jq-full",
      "JobQueueName": "batch-jq-full",
      "Priority": 0,
      "State": "ENABLED",
      "JobQueueType": "EKS",
      "JobStateTimeLimitActions": [
        {
          "Action": "TERMINATE",
          "MaxTimeSeconds": 86400,
          "Reason": "stuck",
          "State": "RUNNABLE"
        }
      ],
      "SchedulingPolicyArn": "arn:aws:batch:us-east-1:000000000000:scheduling-policy/other",
      "ServiceEnvironmentOrder": null,
      "Status": "VALID",
      "StatusReason": null,
      "Tags": {
        "team": "data"
      }
    }
  ],
  "createNowhere": {
    "Status": 400,
    "Code": "ClientException",
    "Message": "arn:aws:batch:us-east-1:000000000000:compute-environment/batch-jq-nowhere does not exist."
  },
  "created": {
    "JobQueueArn": "arn:aws:batch:us-east-1:000000000000:job-queue/batch-jq-full",
    "JobQueueName": "batch-jq-full",
    "ResultMetadata": {}
  },
  "deleteEnabled": {
    "Status": 400,
    "Code": "ClientException",
    "Message": "Cannot delete, job queue arn:aws:batch:us-east-1:000000000000:job-queue/batch-jq-full is not DISABLED"
  },
  "deleteMissing": {
    "Status": 400,
    "Code": "ClientException",
    "Message": "arn:aws:batch:us-east-1:000000000000:job-queue/batch-jq-full does not exist."
  },
  "deleteOtherKind": {
    "Status": 400,
    "Code": "ClientException",
    "Message": "arn:aws:batch:us-east-1:000000000000:compute-environment/batch-jq-plain does not exist."
  },
  "deleteOtherOwner": {
    "Status": 400,
    "Code": "ClientException",
    "Message": "arn:aws:batch:us-east-1:111111111111:job-queue/batch-jq-plain does not exist."
  },
  "deleteOtherSvc": {
    "Status": 400,
    "Code": "ClientException",
    "Message": "arn:aws:ecs:us-east-1:000000000000:job-queue/batch-jq-plain does not exist."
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
      "JobQueueType": "EKS",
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
          "ComputeEnvironment": "batch-jq-environment",
          "Order": 0
        }
      ],
      "JobQueueArn": "arn:aws:batch:us-east-1:000000000000:job-queue/batch-jq-plain",
      "JobQueueName": "batch-jq-plain",
      "Priority": 0,
      "State": "ENABLED",
      "JobQueueType": "ECS",
      "JobStateTimeLimitActions": null,
      "SchedulingPolicyArn": null,
      "ServiceEnvironmentOrder": null,
      "Status": "VALID",
      "StatusReason": null,
      "Tags": null
    }
  ],
  "disassociated": [
    {
      "ComputeEnvironmentOrder": null,
      "JobQueueArn": "arn:aws:batch:us-east-1:000000000000:job-queue/batch-jq-full",
      "JobQueueName": "batch-jq-full",
      "Priority": 0,
      "State": "ENABLED",
      "JobQueueType": "EKS",
      "JobStateTimeLimitActions": [
        {
          "Action": "TERMINATE",
          "MaxTimeSeconds": 86400,
          "Reason": "stuck",
          "State": "RUNNABLE"
        }
      ],
      "SchedulingPolicyArn": "arn:aws:batch:us-east-1:000000000000:scheduling-policy/other",
      "ServiceEnvironmentOrder": null,
      "Status": "VALID",
      "StatusReason": null,
      "Tags": {
        "team": "data"
      }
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
          "ComputeEnvironment": "batch-jq-environment",
          "Order": 0
        }
      ],
      "JobQueueArn": "arn:aws:batch:us-east-1:000000000000:job-queue/batch-jq-plain",
      "JobQueueName": "batch-jq-plain",
      "Priority": 0,
      "State": "ENABLED",
      "JobQueueType": "ECS",
      "JobStateTimeLimitActions": null,
      "SchedulingPolicyArn": null,
      "ServiceEnvironmentOrder": null,
      "Status": "VALID",
      "StatusReason": null,
      "Tags": null
    }
  ],
  "jobs": [
    [
      "FAILED",
      "Job queue deleted",
      true,
      true
    ],
    [
      "FAILED",
      "Job queue deleted",
      true,
      true
    ],
    [
      "FAILED",
      "ended before",
      true,
      true
    ],
    [
      "SUBMITTED",
      "",
      false,
      false
    ]
  ],
  "noEnvironment": {
    "Status": 400,
    "Code": "ClientException",
    "Message": "computeEnvironmentOrder is required"
  },
  "removePolicy": {
    "Status": 400,
    "Code": "ClientException",
    "Message": "schedulingPolicyArn can be replaced but not removed"
  },
  "unnamed": {
    "Status": 400,
    "Code": "ClientException",
    "Message": "jobQueueName is required"
  },
  "updateMissing": {
    "Status": 400,
    "Code": "ClientException",
    "Message": "arn:aws:batch:us-east-1:000000000000:job-queue/batch-jq-full does not exist."
  },
  "updateNowhere": {
    "Status": 400,
    "Code": "ClientException",
    "Message": "arn:aws:batch:us-east-1:000000000000:compute-environment/batch-jq-nowhere does not exist."
  },
  "updated": {
    "JobQueueArn": "arn:aws:batch:us-east-1:000000000000:job-queue/batch-jq-full",
    "JobQueueName": "batch-jq-full",
    "ResultMetadata": {}
  }
}