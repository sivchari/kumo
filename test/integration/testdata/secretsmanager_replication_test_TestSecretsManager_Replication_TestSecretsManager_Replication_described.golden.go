{
  "ARN": "arn:aws:secretsmanager:us-east-1:000000000000:secret:sm-replication-82da46",
  "CreatedDate": "2026-12-28T06:01:04.521Z",
  "DeletedDate": null,
  "Description": null,
  "ExternalSecretRotationMetadata": null,
  "ExternalSecretRotationRoleArn": null,
  "KmsKeyId": null,
  "LastAccessedDate": null,
  "LastChangedDate": "2026-12-28T06:01:04.521Z",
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
      "KmsKeyId": "alias/replica",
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
    "ba001aba-e117-468c-9b67-f273df1650c5": [
      "AWSCURRENT"
    ]
  },
  "ResultMetadata": {}
}