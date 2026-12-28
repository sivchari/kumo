{
  "NextMarker": null,
  "Versions": [
    {
      "Architectures": [
        "x86_64"
      ],
      "CapacityProviderConfig": null,
      "CodeSha256": "ASaDtsVeBmvbo41SC+TCEm7FtIb/p1Qm9hFgPwnnjto=",
      "CodeSize": 16,
      "ConfigSha256": null,
      "DeadLetterConfig": {
        "TargetArn": "arn:aws:sqs:us-east-1:000000000000:dead"
      },
      "Description": null,
      "DurableConfig": null,
      "Environment": null,
      "EphemeralStorage": {
        "Size": 1024
      },
      "FileSystemConfigs": [
        {
          "Arn": "arn:aws:elasticfilesystem:us-east-1:000000000000:access-point/fsap-1",
          "LocalMountPath": "/mnt/data"
        }
      ],
      "FunctionArn": "arn:aws:lambda:us-east-1:000000000000:function:test-function-settings:$LATEST",
      "FunctionName": "test-function-settings",
      "Handler": "index.handler",
      "ImageConfigResponse": {
        "Error": null,
        "ImageConfig": {
          "Command": [
            "app.handler"
          ],
          "EntryPoint": null,
          "WorkingDirectory": null
        }
      },
      "KMSKeyArn": "arn:aws:kms:us-east-1:000000000000:key/settings",
      "LastModified": "2026-12-28T21:15:33.992+0000",
      "LastUpdateStatus": "Successful",
      "LastUpdateStatusReason": null,
      "LastUpdateStatusReasonCode": "",
      "Layers": [
        {
          "Arn": "arn:aws:lambda:us-east-1:000000000000:layer:shared:1",
          "CodeSize": 0,
          "SigningJobArn": null,
          "SigningProfileVersionArn": null
        }
      ],
      "LoggingConfig": {
        "ApplicationLogLevel": "DEBUG",
        "LogFormat": "JSON",
        "LogGroup": "/aws/lambda/test-function-settings",
        "SystemLogLevel": "INFO"
      },
      "MasterArn": null,
      "MemorySize": 128,
      "PackageType": "Zip",
      "RevisionId": "d9679995-ab18-45b9-b9dd-6991e7c4f307",
      "Role": "arn:aws:iam::000000000000:role/test-role",
      "Runtime": "java21",
      "RuntimeVersionConfig": null,
      "SigningJobArn": null,
      "SigningProfileVersionArn": null,
      "SnapStart": {
        "ApplyOn": "PublishedVersions",
        "OptimizationStatus": "Off"
      },
      "State": "Active",
      "StateReason": null,
      "StateReasonCode": "",
      "TenancyConfig": null,
      "Timeout": 3,
      "TracingConfig": {
        "Mode": "Active"
      },
      "Version": "$LATEST",
      "VpcConfig": {
        "Ipv6AllowedForDualStack": false,
        "SecurityGroupIds": [
          "sg-1"
        ],
        "SubnetIds": [
          "subnet-1"
        ],
        "VpcId": null
      }
    },
    {
      "Architectures": [
        "x86_64"
      ],
      "CapacityProviderConfig": null,
      "CodeSha256": "ASaDtsVeBmvbo41SC+TCEm7FtIb/p1Qm9hFgPwnnjto=",
      "CodeSize": 16,
      "ConfigSha256": null,
      "DeadLetterConfig": {
        "TargetArn": "arn:aws:sqs:us-east-1:000000000000:dead"
      },
      "Description": null,
      "DurableConfig": null,
      "Environment": null,
      "EphemeralStorage": {
        "Size": 1024
      },
      "FileSystemConfigs": [
        {
          "Arn": "arn:aws:elasticfilesystem:us-east-1:000000000000:access-point/fsap-1",
          "LocalMountPath": "/mnt/data"
        }
      ],
      "FunctionArn": "arn:aws:lambda:us-east-1:000000000000:function:test-function-settings:1",
      "FunctionName": "test-function-settings",
      "Handler": "index.handler",
      "ImageConfigResponse": {
        "Error": null,
        "ImageConfig": {
          "Command": [
            "app.handler"
          ],
          "EntryPoint": null,
          "WorkingDirectory": null
        }
      },
      "KMSKeyArn": "arn:aws:kms:us-east-1:000000000000:key/settings",
      "LastModified": "2026-12-28T21:15:33.992+0000",
      "LastUpdateStatus": "Successful",
      "LastUpdateStatusReason": null,
      "LastUpdateStatusReasonCode": "",
      "Layers": [
        {
          "Arn": "arn:aws:lambda:us-east-1:000000000000:layer:shared:1",
          "CodeSize": 0,
          "SigningJobArn": null,
          "SigningProfileVersionArn": null
        }
      ],
      "LoggingConfig": {
        "ApplicationLogLevel": "DEBUG",
        "LogFormat": "JSON",
        "LogGroup": "/aws/lambda/test-function-settings",
        "SystemLogLevel": "INFO"
      },
      "MasterArn": null,
      "MemorySize": 128,
      "PackageType": "Zip",
      "RevisionId": "ed5a17ec-a0a1-4cb0-b19a-15fe9e2e233d",
      "Role": "arn:aws:iam::000000000000:role/test-role",
      "Runtime": "java21",
      "RuntimeVersionConfig": null,
      "SigningJobArn": null,
      "SigningProfileVersionArn": null,
      "SnapStart": {
        "ApplyOn": "PublishedVersions",
        "OptimizationStatus": "On"
      },
      "State": "Active",
      "StateReason": null,
      "StateReasonCode": "",
      "TenancyConfig": null,
      "Timeout": 3,
      "TracingConfig": {
        "Mode": "Active"
      },
      "Version": "1",
      "VpcConfig": {
        "Ipv6AllowedForDualStack": false,
        "SecurityGroupIds": [
          "sg-1"
        ],
        "SubnetIds": [
          "subnet-1"
        ],
        "VpcId": null
      }
    }
  ],
  "ResultMetadata": {}
}