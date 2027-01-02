{
  "afterDelete": [
    "events"
  ],
  "duplicateStream": {
    "Status": 400,
    "Code": "ResourceAlreadyExistsException",
    "Message": "The specified log stream already exists: events"
  },
  "events": "early1,early2,late1",
  "missingStream": {
    "Status": 400,
    "Code": "ResourceNotFoundException",
    "Message": "The specified log stream does not exist: missing"
  },
  "sinceSecond": "early2,late1",
  "streams": [
    {
      "Arn": "arn:aws:logs:us-east-1:000000000000:log-group:test-put-get-log-events:log-stream:events",
      "CreationTime": 1798871556712,
      "FirstEventTimestamp": 1798871496712,
      "LastEventTimestamp": 1798871498712,
      "LastIngestionTime": 1798871556713,
      "LogStreamName": "events",
      "StoredBytes": 0,
      "UploadSequenceToken": "bf52e50c-0fa0-4524-bcd9-322a667337e8"
    },
    {
      "Arn": "arn:aws:logs:us-east-1:000000000000:log-group:test-put-get-log-events:log-stream:spare",
      "CreationTime": 1798871556712,
      "FirstEventTimestamp": null,
      "LastEventTimestamp": null,
      "LastIngestionTime": null,
      "LogStreamName": "spare",
      "StoredBytes": 0,
      "UploadSequenceToken": "26b39f7c-856e-4b81-aad5-05b9ff1beabd"
    }
  ],
  "withPrefix": [
    "events"
  ]
}