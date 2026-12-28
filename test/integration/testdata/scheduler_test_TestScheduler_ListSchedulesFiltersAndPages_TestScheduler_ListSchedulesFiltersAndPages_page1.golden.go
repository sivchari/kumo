{
  "Schedules": [
    {
      "Arn": "arn:aws:scheduler:us-east-1:000000000000:schedule/test-filter-group/filter-a",
      "CreationDate": "2026-12-28T14:05:59Z",
      "GroupName": "test-filter-group",
      "LastModificationDate": "2026-12-28T14:05:59Z",
      "Name": "filter-a",
      "State": "ENABLED",
      "Target": {
        "Arn": "arn:aws:sqs:us-east-1:123456789012:my-queue"
      }
    },
    {
      "Arn": "arn:aws:scheduler:us-east-1:000000000000:schedule/test-filter-group/filter-b-disabled",
      "CreationDate": "2026-12-28T14:05:59Z",
      "GroupName": "test-filter-group",
      "LastModificationDate": "2026-12-28T14:05:59Z",
      "Name": "filter-b-disabled",
      "State": "DISABLED",
      "Target": {
        "Arn": "arn:aws:sqs:us-east-1:123456789012:my-queue"
      }
    }
  ],
  "NextToken": "VhoDM53Ha9iw1RulMkc8hHRlc3QtZmlsdGVyLWdyb3VwL2ZpbHRlci1iLWRpc2FibGVk",
  "ResultMetadata": {}
}