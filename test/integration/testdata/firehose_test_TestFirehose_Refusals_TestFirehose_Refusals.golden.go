{
  "batch to a missing stream": {
    "Code": "ResourceNotFoundException"
  },
  "batch without records": {
    "Code": "ValidationException",
    "Status": 400
  },
  "create a used name": {
    "Code": "ResourceInUseException"
  },
  "create without a name": {
    "Code": "ValidationException",
    "Status": 400
  },
  "delete a missing stream": {
    "Code": "ResourceNotFoundException"
  },
  "describe a deleted stream": {
    "Code": "ResourceNotFoundException"
  },
  "describe a missing stream": {
    "Code": "ResourceNotFoundException"
  },
  "list 0 streams": {
    "Code": "ValidationException",
    "Message": "1 validation error detected: Value '0' at 'limit' failed to satisfy constraint: Member must have value greater than or equal to 1",
    "Status": 400
  },
  "list 0 tags": {
    "Code": "ValidationException",
    "Message": "1 validation error detected: Value '0' at 'limit' failed to satisfy constraint: Member must have value greater than or equal to 1",
    "Status": 400
  },
  "list 10001 streams": {
    "Code": "ValidationException",
    "Message": "1 validation error detected: Value '10001' at 'limit' failed to satisfy constraint: Member must have value less than or equal to 10000",
    "Status": 400
  },
  "list 51 tags": {
    "Code": "ValidationException",
    "Message": "1 validation error detected: Value '51' at 'limit' failed to satisfy constraint: Member must have value less than or equal to 50",
    "Status": 400
  },
  "list tags of a missing stream": {
    "Code": "ResourceNotFoundException"
  },
  "put to a missing stream": {
    "Code": "ResourceNotFoundException"
  },
  "put without a name": {
    "Code": "ValidationException",
    "Status": 400
  },
  "tag a missing stream": {
    "Code": "ResourceNotFoundException"
  },
  "tag without tags": {
    "Code": "ValidationException",
    "Status": 400
  },
  "untag a missing stream": {
    "Code": "ResourceNotFoundException"
  },
  "untag without keys": {
    "Code": "ValidationException",
    "Status": 400
  },
  "update a missing destination": {
    "Code": "InvalidArgumentException",
    "Status": 400
  },
  "update a missing stream": {
    "Code": "ResourceNotFoundException"
  },
  "update without a destination": {
    "Code": "ValidationException",
    "Status": 400
  },
  "update without a version": {
    "Code": "ValidationException",
    "Status": 400
  }
}