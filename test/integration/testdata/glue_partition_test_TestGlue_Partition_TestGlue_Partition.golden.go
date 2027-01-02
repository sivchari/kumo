{
  "CatalogId": "catalog-1589324312258787895",
  "CreationTime": "2027-01-02T17:19:26.533Z",
  "DatabaseName": "db",
  "LastAccessTime": "2023-11-14T22:13:20Z",
  "LastAnalyzedTime": null,
  "Parameters": {
    "rows": "10"
  },
  "StorageDescriptor": {
    "AdditionalLocations": null,
    "BucketColumns": null,
    "Columns": [
      {
        "Name": "id",
        "Comment": null,
        "Parameters": null,
        "Type": "bigint"
      }
    ],
    "Compressed": false,
    "InputFormat": null,
    "Location": "s3://bucket/t/dt=2024-01-01/hour=1/",
    "NumberOfBuckets": 0,
    "OutputFormat": null,
    "Parameters": null,
    "SchemaReference": null,
    "SerdeInfo": null,
    "SkewedInfo": null,
    "SortColumns": null,
    "StoredAsSubDirectories": false
  },
  "TableName": "t",
  "Values": [
    "2024-01-01",
    "1"
  ]
}