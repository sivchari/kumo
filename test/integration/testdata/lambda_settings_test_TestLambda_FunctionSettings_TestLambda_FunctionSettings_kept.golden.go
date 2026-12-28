{
  "Architectures": [
    "x86_64"
  ],
  "CapacityProviderConfig": null,
  "CodeSha256": "ASaDtsVeBmvbo41SC+TCEm7FtIb/p1Qm9hFgPwnnjto=",
  "CodeSize": 16,
  "ConfigSha256": null,
  "DeadLetterConfig": {
    "TargetArn": "arn:aws:sns:us-east-1:000000000000:dead"
  },
  "Description": "unrelated",
  "DurableConfig": null,
  "Environment": null,
  "EphemeralStorage": {
    "Size": 2048
  },
  "FileSystemConfigs": [
    {
      "Arn": "arn:aws:elasticfilesystem:us-east-1:000000000000:access-point/fsap-2",
      "LocalMountPath": "/mnt/other"
    }
  ],
  "FunctionArn": "arn:aws:lambda:us-east-1:000000000000:function:test-function-settings",
  "FunctionName": "test-function-settings",
  "Handler": "index.handler",
  "ImageConfigResponse": {
    "Error": null,
    "ImageConfig": {
      "Command": null,
      "EntryPoint": [
        "/entry"
      ],
      "WorkingDirectory": "/var/task"
    }
  },
  "KMSKeyArn": "arn:aws:kms:us-east-1:000000000000:key/other",
  "LastModified": "2026-12-28T21:15:33.995+0000",
  "LastUpdateStatus": "Successful",
  "LastUpdateStatusReason": null,
  "LastUpdateStatusReasonCode": "",
  "Layers": [
    {
      "Arn": "arn:aws:lambda:us-east-1:000000000000:layer:shared:2",
      "CodeSize": 0,
      "SigningJobArn": null,
      "SigningProfileVersionArn": null
    }
  ],
  "LoggingConfig": {
    "ApplicationLogLevel": "",
    "LogFormat": "Text",
    "LogGroup": "/kumo/settings",
    "SystemLogLevel": ""
  },
  "MasterArn": null,
  "MemorySize": 128,
  "PackageType": "Zip",
  "RevisionId": "8e991b2a-0889-4011-9fd6-a56ba72116a7",
  "Role": "arn:aws:iam::000000000000:role/test-role",
  "Runtime": "java21",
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
  "VpcConfig": {
    "Ipv6AllowedForDualStack": true,
    "SecurityGroupIds": [
      "sg-2"
    ],
    "SubnetIds": [
      "subnet-2"
    ],
    "VpcId": null
  },
  "ResultMetadata": {}
}