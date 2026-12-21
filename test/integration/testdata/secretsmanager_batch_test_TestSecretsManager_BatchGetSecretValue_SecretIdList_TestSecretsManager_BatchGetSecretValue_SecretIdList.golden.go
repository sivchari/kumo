{
  "Values": [
    {
      "Name": "sm-batch-a",
      "SecretString": "alpha",
      "VersionStages": [
        "AWSCURRENT"
      ]
    },
    {
      "Name": "sm-batch-b",
      "SecretString": "bravo-2",
      "VersionStages": [
        "AWSCURRENT"
      ]
    }
  ],
  "Errors": [
    {
      "SecretID": "sm-batch-missing",
      "ErrorCode": "ResourceNotFoundException"
    },
    {
      "SecretID": "sm-batch-empty",
      "ErrorCode": "ResourceNotFoundException"
    },
    {
      "SecretID": "sm-batch-doomed",
      "ErrorCode": "InvalidRequestException"
    }
  ]
}