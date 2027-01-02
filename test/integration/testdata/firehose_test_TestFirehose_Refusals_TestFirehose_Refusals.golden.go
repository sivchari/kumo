{
  "a file extension without a dot": {
    "Code": "ValidationException",
    "Status": 400,
    "Message": "1 validation error detected: Value 'json' at 'extendedS3DestinationConfiguration.fileExtension' failed to satisfy constraint: Member must satisfy regular expression pattern: ^$|^\\.[0-9a-z!\\-_.*'()]+$"
  },
  "a long prefix": {
    "Code": "ValidationException",
    "Status": 400,
    "Message": "1 validation error detected: Value 'ppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppp' at 'extendedS3DestinationConfiguration.prefix' failed to satisfy constraint: Member must have length less than or equal to 1024"
  },
  "a malformed bucket": {
    "Code": "ValidationException",
    "Status": 400,
    "Message": "1 validation error detected: Value 'fh-bucket' at 'extendedS3DestinationConfiguration.bucketARN' failed to satisfy constraint: Member must satisfy regular expression pattern: ^arn:.*:s3:::[\\w.\\-]{1,255}$"
  },
  "add a 51st tag": {
    "Code": "LimitExceededException",
    "Status": 400
  },
  "an unknown compression": {
    "Code": "ValidationException",
    "Status": 400,
    "Message": "1 validation error detected: Value 'TAR' at 'extendedS3DestinationConfiguration.compressionFormat' failed to satisfy constraint: Member must satisfy enum value set: [UNCOMPRESSED, GZIP, ZIP, Snappy, HADOOP_SNAPPY]"
  },
  "back up without a backup destination": {
    "Code": "InvalidArgumentException",
    "Status": 400
  },
  "batch 501 records": {
    "Code": "ValidationException",
    "Status": 400,
    "Message": "1 validation error detected: Value at 'records' failed to satisfy constraint: Member must have length less than or equal to 500"
  },
  "batch over 4 MiB": {
    "Code": "InvalidArgumentException",
    "Status": 400
  },
  "batch to a missing stream": {
    "Code": "ResourceNotFoundException",
    "Status": 400
  },
  "batch without records": {
    "Code": "ValidationException",
    "Status": 400
  },
  "buffer a size without an interval": {
    "Code": "InvalidArgumentException",
    "Status": 400
  },
  "buffer longer than 900 seconds": {
    "Code": "ValidationException",
    "Status": 400,
    "Message": "1 validation error detected: Value '901' at 'extendedS3DestinationConfiguration.bufferingHints.intervalInSeconds' failed to satisfy constraint: Member must have value less than or equal to 900"
  },
  "buffer more than 128 MB": {
    "Code": "ValidationException",
    "Status": 400,
    "Message": "1 validation error detected: Value '129' at 'extendedS3DestinationConfiguration.bufferingHints.sizeInMBs' failed to satisfy constraint: Member must have value less than or equal to 128"
  },
  "clear the bucket": {
    "Code": "ValidationException",
    "Status": 400,
    "Message": "1 validation error detected: Value '' at 'extendedS3DestinationUpdate.bucketARN' failed to satisfy constraint: Member must have length greater than or equal to 1"
  },
  "create a source stream without its source": {
    "Code": "InvalidArgumentException",
    "Status": 400
  },
  "create a used name": {
    "Code": "ResourceInUseException",
    "Status": 400
  },
  "create with 51 tags": {
    "Code": "ValidationException",
    "Status": 400,
    "Message": "1 validation error detected: Value at 'tags' failed to satisfy constraint: Member must have length less than or equal to 50"
  },
  "create with a long name": {
    "Code": "ValidationException",
    "Status": 400,
    "Message": "1 validation error detected: Value 'nnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnn' at 'deliveryStreamName' failed to satisfy constraint: Member must have length less than or equal to 64"
  },
  "create with a long tag key": {
    "Code": "ValidationException",
    "Status": 400,
    "Message": "1 validation error detected: Value 'kkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkk' at 'tags.1.member.key' failed to satisfy constraint: Member must have length less than or equal to 128"
  },
  "create with a long tag value": {
    "Code": "ValidationException",
    "Status": 400,
    "Message": "1 validation error detected: Value 'vvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvv' at 'tags.1.member.value' failed to satisfy constraint: Member must have length less than or equal to 256"
  },
  "create with a space": {
    "Code": "ValidationException",
    "Status": 400,
    "Message": "1 validation error detected: Value 'fh refusals' at 'deliveryStreamName' failed to satisfy constraint: Member must satisfy regular expression pattern: ^[a-zA-Z0-9_.-]+$"
  },
  "create with an aws tag": {
    "Code": "ValidationException",
    "Status": 400,
    "Message": "1 validation error detected: Value 'aws:name' at 'tags.1.member.key' failed to satisfy constraint: Member must satisfy regular expression pattern: ^(?!aws:)[\\p{L}\\p{Z}\\p{N}_.:/=+\\-@%]*$"
  },
  "create with two destinations": {
    "Code": "InvalidArgumentException",
    "Status": 400
  },
  "create without a destination": {
    "Code": "InvalidArgumentException",
    "Status": 400
  },
  "create without a name": {
    "Code": "ValidationException",
    "Status": 400,
    "Message": "1 validation error detected: Value '' at 'deliveryStreamName' failed to satisfy constraint: Member must have length greater than or equal to 1"
  },
  "delete a missing stream": {
    "Code": "ResourceNotFoundException",
    "Status": 400
  },
  "describe a deleted stream": {
    "Code": "ResourceNotFoundException",
    "Status": 400
  },
  "describe a missing stream": {
    "Code": "ResourceNotFoundException",
    "Status": 400
  },
  "list 0 streams": {
    "Code": "ValidationException",
    "Status": 400,
    "Message": "1 validation error detected: Value '0' at 'limit' failed to satisfy constraint: Member must have value greater than or equal to 1"
  },
  "list 0 tags": {
    "Code": "ValidationException",
    "Status": 400,
    "Message": "1 validation error detected: Value '0' at 'limit' failed to satisfy constraint: Member must have value greater than or equal to 1"
  },
  "list 10001 streams": {
    "Code": "ValidationException",
    "Status": 400,
    "Message": "1 validation error detected: Value '10001' at 'limit' failed to satisfy constraint: Member must have value less than or equal to 10000"
  },
  "list 51 tags": {
    "Code": "ValidationException",
    "Status": 400,
    "Message": "1 validation error detected: Value '51' at 'limit' failed to satisfy constraint: Member must have value less than or equal to 50"
  },
  "list tags of a missing stream": {
    "Code": "ResourceNotFoundException",
    "Status": 400
  },
  "put a record over 1,000 KiB": {
    "Code": "ValidationException",
    "Status": 400,
    "Message": "1 validation error detected: Value at 'record.data' failed to satisfy constraint: Member must have length less than or equal to 1024000"
  },
  "put to a missing stream": {
    "Code": "ResourceNotFoundException",
    "Status": 400
  },
  "put without a name": {
    "Code": "ValidationException",
    "Status": 400
  },
  "switch to HTTP without a backup bucket": {
    "Code": "InvalidArgumentException",
    "Status": 400
  },
  "switch to OpenSearch": {
    "Code": "InvalidArgumentException",
    "Status": 400
  },
  "switch to Redshift without what it needs": {
    "Code": "InvalidArgumentException",
    "Status": 400
  },
  "tag a missing stream": {
    "Code": "ResourceNotFoundException",
    "Status": 400
  },
  "tag without tags": {
    "Code": "ValidationException",
    "Status": 400
  },
  "untag a missing stream": {
    "Code": "ResourceNotFoundException",
    "Status": 400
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
    "Code": "ResourceNotFoundException",
    "Status": 400
  },
  "update a replaced version": {
    "Code": "ConcurrentModificationException",
    "Status": 400
  },
  "update nothing": {
    "Code": "InvalidArgumentException",
    "Status": 400
  },
  "update two destinations": {
    "Code": "InvalidArgumentException",
    "Status": 400
  },
  "update without a version": {
    "Code": "ValidationException",
    "Status": 400
  },
  "update without an id": {
    "Code": "ValidationException",
    "Status": 400
  }
}