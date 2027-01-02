{
  "Name": "orders",
  "CatalogId": "catalog-1944748352667475044",
  "CreateTime": "2027-01-02T14:17:43.465Z",
  "CreatedBy": null,
  "DatabaseName": "sales",
  "Description": "orders by day",
  "FederatedTable": null,
  "IsMaterializedView": null,
  "IsMultiDialectView": null,
  "IsRegisteredWithLakeFormation": false,
  "LastAccessTime": null,
  "LastAnalyzedTime": null,
  "Owner": "data",
  "Parameters": {
    "metadata_location": "s3://bucket/m.json",
    "table_type": "ICEBERG"
  },
  "PartitionKeys": [
    {
      "Name": "day",
      "Comment": "order day",
      "Parameters": null,
      "Type": "date"
    },
    {
      "Name": "region",
      "Comment": null,
      "Parameters": null,
      "Type": "string"
    }
  ],
  "Retention": 30,
  "Status": null,
  "StorageDescriptor": {
    "AdditionalLocations": null,
    "BucketColumns": [
      "id"
    ],
    "Columns": [
      {
        "Name": "id",
        "Comment": "key",
        "Parameters": {
          "iceberg.field.id": "1"
        },
        "Type": "bigint"
      },
      {
        "Name": "total",
        "Comment": null,
        "Parameters": null,
        "Type": "decimal(10,2)"
      }
    ],
    "Compressed": true,
    "InputFormat": "org.apache.hadoop.mapred.TextInputFormat",
    "Location": "s3://bucket/sales/orders/",
    "NumberOfBuckets": 4,
    "OutputFormat": "org.apache.hadoop.hive.ql.io.HiveIgnoreKeyTextOutputFormat",
    "Parameters": {
      "classification": "csv"
    },
    "SchemaReference": null,
    "SerdeInfo": {
      "Name": "csv",
      "Parameters": {
        "separatorChar": ","
      },
      "SerializationLibrary": "org.apache.hadoop.hive.serde2.OpenCSVSerde"
    },
    "SkewedInfo": null,
    "SortColumns": [
      {
        "Column": "id",
        "SortOrder": 1
      }
    ],
    "StoredAsSubDirectories": true
  },
  "TableType": "EXTERNAL_TABLE",
  "TargetTable": null,
  "UpdateTime": "2027-01-02T14:17:43.465Z",
  "VersionId": null,
  "ViewDefinition": null,
  "ViewExpandedText": "SELECT 1 AS one",
  "ViewOriginalText": "SELECT 1"
}