{
  "messageType": "DATA_MESSAGE",
  "owner": "000000000000",
  "logGroup": "test-subscription-kinesis",
  "logStream": "app/1",
  "subscriptionFilters": [
    "errors"
  ],
  "logEvents": [
    {
      "id": "",
      "timestamp": 0,
      "message": "ERROR 7 disk",
      "extractedFields": {
        "code": "7",
        "level": "ERROR",
        "message": "disk"
      }
    },
    {
      "id": "",
      "timestamp": 0,
      "message": "ERROR 9 net",
      "extractedFields": {
        "code": "9",
        "level": "ERROR",
        "message": "net"
      }
    }
  ]
}