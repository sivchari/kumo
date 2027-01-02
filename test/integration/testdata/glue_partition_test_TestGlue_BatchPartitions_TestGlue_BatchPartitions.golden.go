{
  "1 create": [
    {
      "ErrorDetail": {
        "ErrorCode": "AlreadyExistsException",
        "ErrorMessage": "Partition already exists"
      },
      "PartitionValues": [
        "2024-01-01",
        "1"
      ]
    },
    {
      "ErrorDetail": {
        "ErrorCode": "InvalidInputException",
        "ErrorMessage": "A partition of table t takes 2 values, not 1"
      },
      "PartitionValues": [
        "2024-01-01"
      ]
    }
  ],
  "2 get": [
    "2024-01-01/2",
    "2024-01-01/1"
  ],
  "3 unprocessed": 0,
  "4 update": [
    {
      "ErrorDetail": {
        "ErrorCode": "EntityNotFoundException",
        "ErrorMessage": "Partition of values [\"2024-01-01\" \"9\"] not found"
      },
      "PartitionValueList": [
        "2024-01-01",
        "9"
      ]
    },
    {
      "ErrorDetail": {
        "ErrorCode": "InvalidInputException",
        "ErrorMessage": "The values of a partition cannot be changed"
      },
      "PartitionValueList": [
        "2024-01-01",
        "2"
      ]
    }
  ],
  "5 updated": {
    "rows": "1"
  },
  "6 delete": [
    {
      "ErrorDetail": {
        "ErrorCode": "EntityNotFoundException",
        "ErrorMessage": "Partition of values [\"2024-01-01\" \"9\"] not found"
      },
      "PartitionValues": [
        "2024-01-01",
        "9"
      ]
    }
  ],
  "7 left": [
    "2024-01-01/2"
  ]
}