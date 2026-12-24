{
  "cappedDescribeParameters": [
    50,
    "/page-size/p50"
  ],
  "cappedGetParametersByPath": [
    10,
    "/page-size/p10"
  ],
  "negativeDescribeParameters": {
    "Code": "ValidationException",
    "Message": "1 validation error detected: Value '-1' at 'maxResults' failed to satisfy constraint: Member must have value greater than or equal to 1"
  },
  "negativeGetParametersByPath": {
    "Code": "ValidationException",
    "Message": "1 validation error detected: Value '-1' at 'maxResults' failed to satisfy constraint: Member must have value greater than or equal to 1"
  }
}