{
  "eventTimeWithPrefix": "InvalidParameterException: Cannot order by LastEventTime with a logStreamNamePrefix.",
  "groupLimit": "InvalidParameterException: 1 validation error detected: Value at 'limit' failed to satisfy constraint: Member must have value between 1 and 50",
  "namesAndPrefix": "InvalidParameterException: You cannot specify both logStreamNames and logStreamNamePrefix.",
  "negativeStart": "InvalidParameterException: 1 validation error detected: Value at 'startTime' failed to satisfy constraint: Member must have value greater than or equal to 0",
  "pattern": "InvalidParameterException: 1 validation error detected: Value at 'logGroupNamePattern' failed to satisfy constraint: Member must have length less than or equal to 512 and satisfy regular expression pattern: [\\.\\-_/#A-Za-z0-9]*",
  "prefixAndPattern": "InvalidParameterException: LogGroup name prefix and LogGroup name pattern are mutually exclusive parameters.",
  "streamLimit": "InvalidParameterException: 1 validation error detected: Value at 'limit' failed to satisfy constraint: Member must have value between 1 and 50",
  "unknownOrder": "InvalidParameterException: 1 validation error detected: Value at 'orderBy' failed to satisfy constraint: Member must satisfy enum value set: [LogStreamName, LastEventTime]"
}