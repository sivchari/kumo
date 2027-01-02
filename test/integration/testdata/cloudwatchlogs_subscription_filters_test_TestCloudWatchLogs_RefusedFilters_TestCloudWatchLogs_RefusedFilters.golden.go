{
  "absent function": {
    "Status": 400,
    "Code": "InvalidParameterException",
    "Message": "Could not execute the lambda function. Make sure you have given CloudWatch Logs permission to execute your function."
  },
  "absent group": {
    "Status": 400,
    "Code": "ResourceNotFoundException",
    "Message": "The specified log group does not exist: test-refused-filters-absent"
  },
  "absent stream": {
    "Status": 400,
    "Code": "InvalidParameterException",
    "Message": "Could not deliver test message to specified destination. Check if the destination is valid."
  },
  "default value and dimensions": {
    "Status": 400,
    "Code": "InvalidParameterException",
    "Message": "A metric filter with dimensions cannot have a default value."
  },
  "delete absent metric filter": {
    "Status": 400,
    "Code": "ResourceNotFoundException",
    "Message": "The specified metric filter does not exist."
  },
  "delete absent subscription": {
    "Status": 400,
    "Code": "ResourceNotFoundException",
    "Message": "The specified subscription filter does not exist."
  },
  "group of another class": {
    "Status": 400,
    "Code": "InvalidParameterException",
    "Message": "This operation is only supported on the Standard log class."
  },
  "name with a colon": {
    "Status": 400,
    "Code": "InvalidParameterException",
    "Message": "1 validation error detected: Value at 'filterName' failed to satisfy constraint: Member must satisfy regular expression pattern: [^:*]*"
  },
  "two transformations": {
    "Status": 400,
    "Code": "InvalidParameterException",
    "Message": "1 validation error detected: Value at 'metricTransformations' failed to satisfy constraint: Member must have length equal to 1"
  },
  "unreadable pattern": {
    "Status": 400,
    "Code": "InvalidParameterException",
    "Message": "Invalid filter pattern: If a filter pattern starts with '[' it must end with ']'"
  }
}