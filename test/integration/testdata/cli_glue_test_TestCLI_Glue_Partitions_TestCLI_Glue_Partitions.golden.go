{
  "1 batch-create-partition": {
    "Errors": [
      {
        "ErrorDetail": {
          "ErrorCode": "AlreadyExistsException",
          "ErrorMessage": "Partition already exists"
        },
        "PartitionValues": [
          "1"
        ]
      }
    ]
  },
  "2 batch-update-partition": {
    "Errors": []
  },
  "3 get-partition": {
    "Partition": {
      "DatabaseName": "db",
      "LastAccessTime": null,
      "LastAnalyzedTime": null,
      "Parameters": {
        "k": "v"
      },
      "StorageDescriptor": null,
      "TableName": "t",
      "Values": [
        "1"
      ]
    }
  },
  "4 batch-get-partition": {
    "Partitions": [
      {
        "DatabaseName": "db",
        "LastAccessTime": null,
        "LastAnalyzedTime": null,
        "Parameters": {
          "k": "w"
        },
        "StorageDescriptor": null,
        "TableName": "t",
        "Values": [
          "2"
        ]
      }
    ],
    "UnprocessedKeys": []
  },
  "5 batch-delete-partition": {
    "Errors": []
  },
  "6 get-partitions": {
    "NextToken": null,
    "Partitions": [
      {
        "DatabaseName": "db",
        "LastAccessTime": null,
        "LastAnalyzedTime": null,
        "Parameters": null,
        "StorageDescriptor": null,
        "TableName": "t",
        "Values": [
          "3"
        ]
      }
    ]
  }
}