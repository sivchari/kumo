{
  "Architectures": [
    "x86_64"
  ],
  "CapacityProviderConfig": {
    "LambdaManagedInstancesCapacityProviderConfig": {
      "CapacityProviderArn": "arn:aws:lambda:us-east-1:000000000000:capacity-provider:test",
      "ExecutionEnvironmentMemoryGiBPerVCpu": 4,
      "PerExecutionEnvironmentMaxConcurrency": 16
    }
  },
  "CodeSha256": "ASaDtsVeBmvbo41SC+TCEm7FtIb/p1Qm9hFgPwnnjto=",
  "CodeSize": 16,
  "ConfigSha256": null,
  "DeadLetterConfig": null,
  "Description": null,
  "DurableConfig": null,
  "Environment": null,
  "EphemeralStorage": {
    "Size": 512
  },
  "FileSystemConfigs": null,
  "FunctionArn": "arn:aws:lambda:us-east-1:000000000000:function:test-capacity-provider",
  "FunctionName": "test-capacity-provider",
  "Handler": "index.handler",
  "ImageConfigResponse": null,
  "KMSKeyArn": null,
  "LastModified": "2026-12-28T21:16:56.820+0000",
  "LastUpdateStatus": "Successful",
  "LastUpdateStatusReason": null,
  "LastUpdateStatusReasonCode": "",
  "Layers": null,
  "LoggingConfig": {
    "ApplicationLogLevel": "INFO",
    "LogFormat": "JSON",
    "LogGroup": "/aws/lambda/test-capacity-provider",
    "SystemLogLevel": "INFO"
  },
  "MasterArn": null,
  "MemorySize": 32768,
  "PackageType": "Zip",
  "RevisionId": "39de814f-e801-461c-ab60-cdce02244568",
  "Role": "arn:aws:iam::000000000000:role/test-role",
  "Runtime": "python3.12",
  "RuntimeVersionConfig": null,
  "SigningJobArn": null,
  "SigningProfileVersionArn": null,
  "SnapStart": {
    "ApplyOn": "None",
    "OptimizationStatus": "Off"
  },
  "State": "Active",
  "StateReason": null,
  "StateReasonCode": "",
  "TenancyConfig": null,
  "Timeout": 3,
  "TracingConfig": {
    "Mode": "PassThrough"
  },
  "Version": "$LATEST",
  "VpcConfig": null,
  "ResultMetadata": {}
}