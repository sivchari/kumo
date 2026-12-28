{
  "codes": {
    "delete a default group": "InvalidDBParameterGroupState",
    "move an instance to an unknown group": "DBParameterGroupNotFound"
  },
  "group": [
    {
      "DBParameterGroupArn": "arn:aws:rds:us-east-1:000000000000:pg:default.mysql8.0",
      "DBParameterGroupFamily": "mysql8.0",
      "DBParameterGroupName": "default.mysql8.0",
      "Description": "Default parameter group for mysql8.0"
    }
  ],
  "instance": [
    {
      "DBParameterGroupName": "default.mysql8.0",
      "ParameterApplyStatus": "in-sync"
    }
  ],
  "parameters": [],
  "upgraded": [
    {
      "DBParameterGroupName": "default.mysql8.4",
      "ParameterApplyStatus": "in-sync"
    }
  ]
}