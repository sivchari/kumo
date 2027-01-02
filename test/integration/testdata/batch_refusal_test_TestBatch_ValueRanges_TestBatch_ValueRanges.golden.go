{
  "arrayLargest": "accepted",
  "arraySmallest": "accepted",
  "arrayTooLarge": {
    "Status": 400,
    "Code": "ClientException",
    "Message": "arrayProperties.size must be between 2 and 10000"
  },
  "arrayTooSmall": {
    "Status": 400,
    "Code": "ClientException",
    "Message": "arrayProperties.size must be between 2 and 10000"
  },
  "attemptsLeast": "accepted",
  "attemptsMost": "accepted",
  "attemptsNone": {
    "Status": 400,
    "Code": "ClientException",
    "Message": "retryStrategy.attempts must be between 1 and 10"
  },
  "attemptsTooMany": {
    "Status": 400,
    "Code": "ClientException",
    "Message": "retryStrategy.attempts must be between 1 and 10"
  },
  "conditionsTooMany": {
    "Status": 400,
    "Code": "ClientException",
    "Message": "retryStrategy.evaluateOnExit can have at most 10 entries"
  },
  "conditionsWithoutAttempts": {
    "Status": 400,
    "Code": "ClientException",
    "Message": "retryStrategy.attempts is required with evaluateOnExit"
  },
  "decayLongest": "accepted",
  "decayTooLong": {
    "Status": 400,
    "Code": "ClientException",
    "Message": "shareDecaySeconds can be at most 604800"
  },
  "definitionName": {
    "Status": 400,
    "Code": "ClientException",
    "Message": "jobDefinitionName must be up to 128 letters, numbers, hyphens and underscores"
  },
  "definitionTags": {
    "Status": 400,
    "Code": "ClientException",
    "Message": "a tag key must be 1 to 128 characters"
  },
  "definitionType": {
    "Status": 400,
    "Code": "ClientException",
    "Message": "type must be one of container, multinode"
  },
  "definitions100": "accepted",
  "definitions101": {
    "Status": 400,
    "Code": "ClientException",
    "Message": "jobDefinitions can have at most 100 entries"
  },
  "dependenciesMost": "accepted",
  "dependenciesTooMany": {
    "Status": 400,
    "Code": "ClientException",
    "Message": "dependsOn can have at most 20 entries"
  },
  "environments100": "accepted",
  "environments101": {
    "Status": 400,
    "Code": "ClientException",
    "Message": "computeEnvironments can have at most 100 entries"
  },
  "fourEnvironments": {
    "Status": 400,
    "Code": "ClientException",
    "Message": "computeEnvironmentOrder can have at most 3 entries"
  },
  "jobAttempts": {
    "Status": 400,
    "Code": "ClientException",
    "Message": "retryStrategy.attempts must be between 1 and 10"
  },
  "jobNameLongest": "accepted",
  "jobNameStartsWithHyphen": {
    "Status": 400,
    "Code": "ClientException",
    "Message": "jobName must be up to 128 letters, numbers, hyphens and underscores"
  },
  "jobNameTooLong": {
    "Status": 400,
    "Code": "ClientException",
    "Message": "jobName must be up to 128 letters, numbers, hyphens and underscores"
  },
  "jobPriority": {
    "Status": 400,
    "Code": "ClientException",
    "Message": "schedulingPriorityOverride must be between 0 and 9999"
  },
  "jobTags": {
    "Status": 400,
    "Code": "ClientException",
    "Message": "a tag key must be 1 to 128 characters"
  },
  "jobTimeout": {
    "Status": 400,
    "Code": "ClientException",
    "Message": "timeout.attemptDurationSeconds must be at least 60"
  },
  "jobs100": "accepted",
  "jobs101": {
    "Status": 400,
    "Code": "ClientException",
    "Message": "jobs can have at most 100 entries"
  },
  "limitAction": {
    "Status": 400,
    "Code": "ClientException",
    "Message": "jobStateTimeLimitActions.action must be one of CANCEL, TERMINATE"
  },
  "limitState": {
    "Status": 400,
    "Code": "ClientException",
    "Message": "jobStateTimeLimitActions.state must be one of RUNNABLE"
  },
  "limitTooLong": {
    "Status": 400,
    "Code": "ClientException",
    "Message": "jobStateTimeLimitActions.maxTimeSeconds must be between 600 and 86400"
  },
  "limitTooShort": {
    "Status": 400,
    "Code": "ClientException",
    "Message": "jobStateTimeLimitActions.maxTimeSeconds must be between 600 and 86400"
  },
  "limitWithoutReason": {
    "Status": 400,
    "Code": "ClientException",
    "Message": "jobStateTimeLimitActions need action, maxTimeSeconds, reason and state"
  },
  "listTooMany": {
    "Status": 400,
    "Code": "ClientException",
    "Message": "maxResults must be between 1 and 100"
  },
  "managed": "accepted",
  "managedWithReservation": {
    "Status": 400,
    "Code": "ClientException",
    "Message": "unmanagedvCpus is only supported for UNMANAGED compute environments"
  },
  "managedWithoutResources": {
    "Status": 400,
    "Code": "ClientException",
    "Message": "computeResources is required for MANAGED compute environments"
  },
  "multinodeWithoutNodes": {
    "Status": 400,
    "Code": "ClientException",
    "Message": "nodeProperties is required for multinode job definitions"
  },
  "nameLongest": "accepted",
  "nameTooLong": {
    "Status": 400,
    "Code": "ClientException",
    "Message": "computeEnvironmentName must be up to 128 letters, numbers, hyphens and underscores"
  },
  "nameWithSlash": {
    "Status": 400,
    "Code": "ClientException",
    "Message": "computeEnvironmentName must be up to 128 letters, numbers, hyphens and underscores"
  },
  "noPolicies": {
    "Status": 400,
    "Code": "ClientException",
    "Message": "arns is required"
  },
  "noProperties": {
    "Status": 400,
    "Code": "ClientException",
    "Message": "containerProperties, ecsProperties or eksProperties is required"
  },
  "platform": {
    "Status": 400,
    "Code": "ClientException",
    "Message": "platformCapabilities must be one of EC2, FARGATE, MANAGED_INSTANCES"
  },
  "policies100": "accepted",
  "policies101": {
    "Status": 400,
    "Code": "ClientException",
    "Message": "arns can have at most 100 entries"
  },
  "priorityHighest": "accepted",
  "priorityNegative": {
    "Status": 400,
    "Code": "ClientException",
    "Message": "schedulingPriority must be between 0 and 9999"
  },
  "priorityTooHigh": {
    "Status": 400,
    "Code": "ClientException",
    "Message": "schedulingPriority must be between 0 and 9999"
  },
  "queueName": {
    "Status": 400,
    "Code": "ClientException",
    "Message": "jobQueueName must be up to 128 letters, numbers, hyphens and underscores"
  },
  "queueState": {
    "Status": 400,
    "Code": "ClientException",
    "Message": "state must be one of ENABLED, DISABLED"
  },
  "queues100": "accepted",
  "queues101": {
    "Status": 400,
    "Code": "ClientException",
    "Message": "jobQueues can have at most 100 entries"
  },
  "reasonLongest": {
    "Status": 400,
    "Code": "ClientException",
    "Message": "arn:aws:batch:us-east-1:000000000000:job/batch-range-missing does not exist."
  },
  "reasonTooLong": {
    "Status": 400,
    "Code": "ClientException",
    "Message": "reason can be at most 1024 characters"
  },
  "reservationTooHigh": {
    "Status": 400,
    "Code": "ClientException",
    "Message": "computeReservation must be between 0 and 99"
  },
  "reservationTooLow": {
    "Status": 400,
    "Code": "ClientException",
    "Message": "computeReservation must be between 0 and 99"
  },
  "resourceType": {
    "Status": 400,
    "Code": "ClientException",
    "Message": "computeResources.type must be one of EC2, SPOT, FARGATE, FARGATE_SPOT, ECS_MANAGED_INSTANCES"
  },
  "shareIdentifier": {
    "Status": 400,
    "Code": "ClientException",
    "Message": "shareIdentifier must be up to 255 letters and numbers, optionally followed by *"
  },
  "shareIdentifierLongest": "accepted",
  "state": {
    "Status": 400,
    "Code": "ClientException",
    "Message": "state must be one of ENABLED, DISABLED"
  },
  "tagEmptyKey": {
    "Status": 400,
    "Code": "ClientException",
    "Message": "a tag key must be 1 to 128 characters"
  },
  "tagKeyTooLong": {
    "Status": 400,
    "Code": "ClientException",
    "Message": "a tag key must be 1 to 128 characters"
  },
  "tagLongest": "accepted",
  "tagValueTooLong": {
    "Status": 400,
    "Code": "ClientException",
    "Message": "a tag value can be at most 256 characters"
  },
  "threeEnvironments": "accepted",
  "timeoutShortest": "accepted",
  "timeoutTooShort": {
    "Status": 400,
    "Code": "ClientException",
    "Message": "timeout.attemptDurationSeconds must be at least 60"
  },
  "type": {
    "Status": 400,
    "Code": "ClientException",
    "Message": "type must be one of MANAGED, UNMANAGED"
  },
  "typeLowerCase": "accepted",
  "unmanagedWithoutRole": {
    "Status": 400,
    "Code": "ClientException",
    "Message": "serviceRole is required for UNMANAGED compute environments"
  },
  "untagKeyTooLong": {
    "Status": 400,
    "Code": "ClientException",
    "Message": "a tag key must be 1 to 128 characters"
  },
  "updateFourEnvironments": {
    "Status": 400,
    "Code": "ClientException",
    "Message": "computeEnvironmentOrder can have at most 3 entries"
  },
  "updateLimit": {
    "Status": 400,
    "Code": "ClientException",
    "Message": "jobStateTimeLimitActions.maxTimeSeconds must be between 600 and 86400"
  },
  "updateQueueState": {
    "Status": 400,
    "Code": "ClientException",
    "Message": "state must be one of ENABLED, DISABLED"
  },
  "updateResourceType": {
    "Status": 400,
    "Code": "ClientException",
    "Message": "computeResources.type must be one of EC2, SPOT, FARGATE, FARGATE_SPOT, ECS_MANAGED_INSTANCES"
  },
  "updateState": {
    "Status": 400,
    "Code": "ClientException",
    "Message": "state must be one of ENABLED, DISABLED"
  },
  "updateTimeoutLongest": "accepted",
  "updateTimeoutShortest": "accepted",
  "updateTimeoutTooLong": {
    "Status": 400,
    "Code": "ClientException",
    "Message": "updatePolicy.jobExecutionTimeoutMinutes must be between 1 and 7200"
  },
  "updateTimeoutTooShort": {
    "Status": 400,
    "Code": "ClientException",
    "Message": "updatePolicy.jobExecutionTimeoutMinutes must be between 1 and 7200"
  },
  "weightTooHigh": {
    "Status": 400,
    "Code": "ClientException",
    "Message": "weightFactor must be between 0.0001 and 999.9999"
  },
  "weightTooLow": {
    "Status": 400,
    "Code": "ClientException",
    "Message": "weightFactor must be between 0.0001 and 999.9999"
  }
}