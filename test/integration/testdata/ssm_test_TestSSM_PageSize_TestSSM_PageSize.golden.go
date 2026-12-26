{
  "defaultDescribeParameters": [
    50,
    true
  ],
  "defaultGetParametersByPath": [
    10,
    true
  ],
  "refusals": {
    "negativeDescribeParameters": {
      "Code": "ValidationException",
      "Message": "1 validation error detected: Value '-1' at 'maxResults' failed to satisfy constraint: Member must have value greater than or equal to 1"
    },
    "negativeGetParametersByPath": {
      "Code": "ValidationException",
      "Message": "1 validation error detected: Value '-1' at 'maxResults' failed to satisfy constraint: Member must have value greater than or equal to 1"
    },
    "overDescribeParameters": {
      "Code": "ValidationException",
      "Message": "1 validation error detected: Value '51' at 'maxResults' failed to satisfy constraint: Member must have value less than or equal to 50"
    },
    "overGetParametersByPath": {
      "Code": "ValidationException",
      "Message": "1 validation error detected: Value '11' at 'maxResults' failed to satisfy constraint: Member must have value less than or equal to 10"
    },
    "zeroDescribeParameters": {
      "Code": "ValidationException",
      "Message": "1 validation error detected: Value '0' at 'maxResults' failed to satisfy constraint: Member must have value greater than or equal to 1"
    },
    "zeroGetParametersByPath": {
      "Code": "ValidationException",
      "Message": "1 validation error detected: Value '0' at 'maxResults' failed to satisfy constraint: Member must have value greater than or equal to 1"
    }
  }
}