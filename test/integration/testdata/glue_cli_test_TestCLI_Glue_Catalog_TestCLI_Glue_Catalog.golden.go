{
  "get-database": {
    "Database": {
      "CreateTableDefaultPermissions": null,
      "Description": "changed",
      "FederatedDatabase": null,
      "LocationUri": null,
      "Name": "db",
      "Parameters": null,
      "TargetDatabase": null
    }
  },
  "get-partition-indexes": {
    "NextToken": null,
    "PartitionIndexDescriptorList": [
      {
        "BackfillErrors": null,
        "IndexName": "by_day",
        "IndexStatus": "ACTIVE",
        "Keys": [
          {
            "Name": "day",
            "Type": "date"
          }
        ]
      }
    ]
  },
  "get-table": {
    "Table": {
      "CreatedBy": null,
      "DatabaseName": "db",
      "Description": "updated",
      "FederatedTable": null,
      "IsMaterializedView": null,
      "IsMultiDialectView": null,
      "IsRegisteredWithLakeFormation": false,
      "LastAccessTime": null,
      "LastAnalyzedTime": null,
      "Name": "t",
      "Owner": null,
      "Parameters": null,
      "PartitionKeys": [
        {
          "Comment": null,
          "Name": "day",
          "Parameters": null,
          "Type": "date"
        }
      ],
      "Retention": 0,
      "Status": null,
      "StorageDescriptor": null,
      "TableType": null,
      "TargetTable": null,
      "VersionId": "1",
      "ViewDefinition": null,
      "ViewExpandedText": null,
      "ViewOriginalText": null
    }
  },
  "get-table-version": {
    "TableVersion": {
      "Table": {
        "CreatedBy": null,
        "DatabaseName": "db",
        "Description": null,
        "FederatedTable": null,
        "IsMaterializedView": null,
        "IsMultiDialectView": null,
        "IsRegisteredWithLakeFormation": false,
        "LastAccessTime": null,
        "LastAnalyzedTime": null,
        "Name": "t",
        "Owner": null,
        "Parameters": null,
        "PartitionKeys": [
          {
            "Comment": null,
            "Name": "day",
            "Parameters": null,
            "Type": "date"
          }
        ],
        "Retention": 0,
        "Status": null,
        "StorageDescriptor": {
          "AdditionalLocations": null,
          "BucketColumns": null,
          "Columns": null,
          "Compressed": false,
          "InputFormat": null,
          "Location": "s3://bucket/t/",
          "NumberOfBuckets": 0,
          "OutputFormat": null,
          "Parameters": null,
          "SchemaReference": null,
          "SerdeInfo": null,
          "SkewedInfo": null,
          "SortColumns": null,
          "StoredAsSubDirectories": false
        },
        "TableType": null,
        "TargetTable": null,
        "VersionId": "0",
        "ViewDefinition": null,
        "ViewExpandedText": null,
        "ViewOriginalText": null
      },
      "VersionId": "0"
    }
  }
}