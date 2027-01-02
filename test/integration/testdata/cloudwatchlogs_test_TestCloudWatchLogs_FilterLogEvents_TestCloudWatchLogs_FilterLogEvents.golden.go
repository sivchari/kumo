{
  "logStreamNames": {
    "Pages": [
      "app-2:ERROR broke,app-2:INFO fine,db-1:ERROR broke,db-1:INFO fine"
    ],
    "Ended": true
  },
  "logStreamsPrefix": {
    "Pages": [
      "app-1:ERROR broke,app-1:INFO fine,app-2:ERROR broke,app-2:INFO fine"
    ],
    "Ended": true
  },
  "pattern": [
    {
      "EventId": "1798871262001-0-8d60d852b22ae254",
      "IngestionTime": 1798871322001,
      "LogStreamName": "app-1",
      "Message": "ERROR broke",
      "Timestamp": 1798871262001
    },
    {
      "EventId": "1798871262003-0-c234ce692c53790c",
      "IngestionTime": 1798871322001,
      "LogStreamName": "app-2",
      "Message": "ERROR broke",
      "Timestamp": 1798871262003
    },
    {
      "EventId": "1798871262005-0-5950cd87feec552a",
      "IngestionTime": 1798871322001,
      "LogStreamName": "db-1",
      "Message": "ERROR broke",
      "Timestamp": 1798871262005
    }
  ]
}