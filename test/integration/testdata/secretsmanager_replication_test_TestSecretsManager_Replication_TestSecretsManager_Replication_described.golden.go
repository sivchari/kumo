{
  "ARN": "arn:aws:secretsmanager:us-east-1:000000000000:secret:sm-replication-480118",
  "CreatedDate": "2026-12-28T22:51:47.28Z",
  "DeletedDate": null,
  "Description": null,
  "ExternalSecretRotationMetadata": null,
  "ExternalSecretRotationRoleArn": null,
  "KmsKeyId": null,
  "LastAccessedDate": null,
  "LastChangedDate": "2026-12-28T22:51:47.28Z",
  "LastRotatedDate": null,
  "Name": "sm-replication",
  "NextRotationDate": null,
  "OwningService": null,
  "PrimaryRegion": "us-east-1",
  "ReplicationStatus": [
    {
      "KmsKeyId": "alias/aws/secretsmanager",
      "LastAccessedDate": null,
      "Region": "eu-west-1",
      "Status": "InSync",
      "StatusMessage": null
    },
    {
      "KmsKeyId": "alias/rotated",
      "LastAccessedDate": null,
      "Region": "ap-northeast-1",
      "Status": "InSync",
      "StatusMessage": null
    }
  ],
  "RotationEnabled": false,
  "RotationLambdaARN": null,
  "RotationRules": null,
  "Tags": null,
  "Type": null,
  "VersionIdsToStages": {
    "e204facb-e6ed-4be0-9e7a-b8d3d48f040f": [
      "AWSCURRENT"
    ]
  },
  "ResultMetadata": {}
}