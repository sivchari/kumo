{
  "hive": {
    "columns": [
      "id bigint",
      "price decimal(10,2)",
      "tags array\u003cvarchar(8)\u003e",
      "at struct\u003cx:int,m:map\u003cstring,double\u003e\u003e"
    ],
    "metadata": {
      "current-schema-id": 0,
      "current-snapshot-id": -1,
      "default-sort-order-id": 0,
      "default-spec-id": 0,
      "format-version": 2,
      "last-column-id": 10,
      "last-partition-id": 1000,
      "last-sequence-number": 0,
      "metadata-log": [],
      "partition-specs": [
        {
          "fields": [
            {
              "field-id": 1000,
              "name": "day",
              "source-id": 5,
              "transform": "identity"
            }
          ],
          "spec-id": 0
        }
      ],
      "properties": {},
      "schemas": [
        {
          "fields": [
            {
              "doc": "key",
              "id": 1,
              "name": "id",
              "required": false,
              "type": "long"
            },
            {
              "id": 2,
              "name": "price",
              "required": false,
              "type": "decimal(10, 2)"
            },
            {
              "id": 3,
              "name": "tags",
              "required": false,
              "type": {
                "element": "string",
                "element-id": 6,
                "element-required": false,
                "type": "list"
              }
            },
            {
              "id": 4,
              "name": "at",
              "required": false,
              "type": {
                "fields": [
                  {
                    "id": 7,
                    "name": "x",
                    "required": false,
                    "type": "int"
                  },
                  {
                    "id": 8,
                    "name": "m",
                    "required": false,
                    "type": {
                      "key": "string",
                      "key-id": 9,
                      "type": "map",
                      "value": "double",
                      "value-id": 10,
                      "value-required": false
                    }
                  }
                ],
                "type": "struct"
              }
            },
            {
              "id": 5,
              "name": "day",
              "required": false,
              "type": "date"
            }
          ],
          "schema-id": 0,
          "type": "struct"
        }
      ],
      "snapshot-log": [],
      "snapshots": [],
      "sort-orders": [
        {
          "fields": [],
          "order-id": 0
        }
      ]
    },
    "parameters": {
      "classification": "parquet",
      "table_type": "ICEBERG"
    },
    "type": "EXTERNAL_TABLE"
  },
  "native": {
    "columns": [
      "id bigint",
      "price decimal(10,2)",
      "tags array\u003cstring\u003e",
      "at timestamp"
    ],
    "metadata": {
      "current-schema-id": 0,
      "current-snapshot-id": -1,
      "default-sort-order-id": 1,
      "default-spec-id": 0,
      "format-version": 2,
      "last-column-id": 9,
      "last-partition-id": 1000,
      "last-sequence-number": 0,
      "metadata-log": [],
      "partition-specs": [
        {
          "fields": [
            {
              "field-id": 1000,
              "name": "at_day",
              "source-id": 4,
              "transform": "day"
            }
          ],
          "spec-id": 0
        }
      ],
      "properties": {
        "write.format.default": "parquet"
      },
      "schemas": [
        {
          "fields": [
            {
              "id": 1,
              "name": "id",
              "required": true,
              "type": "long"
            },
            {
              "id": 2,
              "name": "price",
              "required": false,
              "type": "decimal(10, 2)"
            },
            {
              "id": 3,
              "name": "tags",
              "required": false,
              "type": {
                "element": "string",
                "element-id": 9,
                "element-required": false,
                "type": "list"
              }
            },
            {
              "id": 4,
              "name": "at",
              "required": false,
              "type": "timestamptz"
            }
          ],
          "identifier-field-ids": [
            1
          ],
          "schema-id": 0,
          "type": "struct"
        }
      ],
      "snapshot-log": [],
      "snapshots": [],
      "sort-orders": [
        {
          "fields": [],
          "order-id": 0
        },
        {
          "fields": [
            {
              "direction": "desc",
              "null-order": "nulls-last",
              "source-id": 1,
              "transform": "identity"
            }
          ],
          "order-id": 1
        }
      ]
    },
    "parameters": {
      "table_type": "ICEBERG"
    },
    "type": "EXTERNAL_TABLE"
  }
}