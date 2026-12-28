{
  "failed history": [
    {
      "id": 1,
      "input": "{}",
      "previous": 0,
      "roleArn": "arn:aws:iam::000000000000:role/test-role",
      "type": "ExecutionStarted"
    },
    {
      "failed": [
        "Boom",
        "c"
      ],
      "id": 2,
      "previous": 1,
      "type": "ExecutionFailed"
    }
  ],
  "stopped": {
    "Status": "ABORTED",
    "Output": "",
    "Error": "Ops.Stop",
    "Cause": "by hand"
  },
  "stopped history": [
    {
      "id": 1,
      "input": "{\"n\": 1}",
      "previous": 0,
      "roleArn": "arn:aws:iam::000000000000:role/test-role",
      "type": "ExecutionStarted"
    },
    {
      "aborted": [
        "Ops.Stop",
        "by hand"
      ],
      "id": 2,
      "previous": 1,
      "type": "ExecutionAborted"
    }
  ],
  "succeeded after stop": {
    "Status": "SUCCEEDED",
    "Output": "{}",
    "Error": "",
    "Cause": ""
  }
}