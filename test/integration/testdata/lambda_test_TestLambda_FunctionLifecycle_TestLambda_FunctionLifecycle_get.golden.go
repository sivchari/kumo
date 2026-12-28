{
  "Code": {
    "ImageUri": null,
    "Location": "http://localhost:4862/lambda-code/test-function-lifecycle",
    "RepositoryType": "S3",
    "ResolvedImageUri": null,
    "SourceKMSKeyArn": null
  },
  "Concurrency": null,
  "Configuration": {
    "Architectures": [
      "x86_64"
    ],
    "CapacityProviderConfig": null,
    "CodeSha256": "ASaDtsVeBmvbo41SC+TCEm7FtIb/p1Qm9hFgPwnnjto=",
    "CodeSize": 16,
    "ConfigSha256": null,
    "DeadLetterConfig": null,
    "Description": "created",
    "DurableConfig": null,
    "Environment": {
      "Error": null,
      "Variables": {
        "STAGE": "dev"
      }
    },
    "EphemeralStorage": {
      "Size": 512
    },
    "FileSystemConfigs": null,
    "FunctionArn": "arn:aws:lambda:us-east-1:000000000000:function:test-function-lifecycle",
    "FunctionName": "test-function-lifecycle",
    "Handler": "index.handler",
    "ImageConfigResponse": null,
    "KMSKeyArn": null,
    "LastModified": "2026-12-28T21:16:56.824+0000",
    "LastUpdateStatus": "Successful",
    "LastUpdateStatusReason": null,
    "LastUpdateStatusReasonCode": "",
    "Layers": null,
    "LoggingConfig": {
      "ApplicationLogLevel": "",
      "LogFormat": "Text",
      "LogGroup": "/aws/lambda/test-function-lifecycle",
      "SystemLogLevel": ""
    },
    "MasterArn": null,
    "MemorySize": 128,
    "PackageType": "Zip",
    "RevisionId": "e0948d8c-469a-4889-89c8-e6777adb9bd4",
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
    "VpcConfig": null
  },
  "Tags": {
    "team": "a"
  },
  "TagsError": null,
  "ResultMetadata": {}
}