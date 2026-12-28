{
  "disable by another name": {
    "Code": "ValidationException",
    "Message": "TimeToLive is active on a different AttributeName: current AttributeName is ttl"
  },
  "disable while off": {
    "Code": "ValidationException",
    "Message": "TimeToLive is already disabled"
  },
  "enable twice": {
    "Code": "ValidationException",
    "Message": "TimeToLive is already enabled"
  },
  "missing table": {
    "Code": "ResourceNotFoundException",
    "Message": "Requested resource not found: Table: test-no-such-table not found"
  },
  "no attribute name": {
    "Code": "ValidationException",
    "Message": "1 validation error detected: Value at 'timeToLiveSpecification.attributeName' failed to satisfy constraint: Member must have length between 1 and 255"
  }
}