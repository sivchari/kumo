{
  "afterDelete": [
    "test-log-groups/beta"
  ],
  "created": [
    {
      "Arn": "arn:aws:logs:us-east-1:000000000000:log-group:test-log-groups/alpha:*",
      "BearerTokenAuthenticationEnabled": null,
      "CreationTime": 1798871429056,
      "DataProtectionStatus": "",
      "DeletionProtectionEnabled": null,
      "InheritedProperties": null,
      "KmsKeyId": null,
      "LogGroupArn": "arn:aws:logs:us-east-1:000000000000:log-group:test-log-groups/alpha",
      "LogGroupClass": "STANDARD",
      "LogGroupName": "test-log-groups/alpha",
      "MetricFilterCount": 0,
      "RetentionInDays": null,
      "StoredBytes": 0
    },
    {
      "Arn": "arn:aws:logs:us-east-1:000000000000:log-group:test-log-groups/beta:*",
      "BearerTokenAuthenticationEnabled": null,
      "CreationTime": 1798871429057,
      "DataProtectionStatus": "",
      "DeletionProtectionEnabled": null,
      "InheritedProperties": null,
      "KmsKeyId": null,
      "LogGroupArn": "arn:aws:logs:us-east-1:000000000000:log-group:test-log-groups/beta",
      "LogGroupClass": "STANDARD",
      "LogGroupName": "test-log-groups/beta",
      "MetricFilterCount": 0,
      "RetentionInDays": null,
      "StoredBytes": 0
    }
  ],
  "deleteMissing": {
    "Status": 400,
    "Code": "ResourceNotFoundException",
    "Message": "The specified log group does not exist: test-log-groups/alpha"
  },
  "duplicate": {
    "Status": 400,
    "Code": "ResourceAlreadyExistsException",
    "Message": "The specified log group already exists: test-log-groups/alpha"
  }
}