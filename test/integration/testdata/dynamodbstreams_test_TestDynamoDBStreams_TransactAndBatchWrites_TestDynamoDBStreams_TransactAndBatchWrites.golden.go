{
  "NextShardIterator": "eyJzdHJlYW1Bcm4iOiJhcm46YXdzOmR5bmFtb2RiOnVzLWVhc3QtMTowMDAwMDAwMDAwMDA6dGFibGUvdGVzdC1zdHJlYW1zLXRyYW5zYWN0aW9ucy9zdHJlYW0vMjAyNi0xMi0yOVQwNTowMToxNC45MzgiLCJzaGFyZElkIjoic2hhcmRJZC0wMDAwMDAwMDAwMDAiLCJmcm9tIjp7IlNlcXVlbmNlTnVtYmVyIjoiMDAxNzk4NDg4MDc0OTQwNjU0MDAwIiwiSW5jbHVzaXZlIjpmYWxzZX0sImV4cGlyZXNBdCI6IjIwMjYtMTItMjlUMDU6MTY6MTQuOTQyNzcyKzA5OjAwIn0=",
  "Records": [
    {
      "AwsRegion": "us-east-1",
      "Dynamodb": {
        "ApproximateCreationDateTime": "2026-12-28T20:01:14Z",
        "Keys": {
          "pk": {
            "Value": "kept"
          }
        },
        "NewImage": {
          "data": {
            "Value": "x"
          },
          "pk": {
            "Value": "kept"
          }
        },
        "OldImage": null,
        "SequenceNumber": "001798488074939684000",
        "SizeBytes": 100,
        "StreamViewType": "NEW_AND_OLD_IMAGES"
      },
      "EventID": "34f2a8d7-db08-4fd1-98aa-f730f48b0489",
      "EventName": "INSERT",
      "EventSource": "aws:dynamodb",
      "EventVersion": "1.1",
      "UserIdentity": null
    },
    {
      "AwsRegion": "us-east-1",
      "Dynamodb": {
        "ApproximateCreationDateTime": "2026-12-28T20:01:14Z",
        "Keys": {
          "pk": {
            "Value": "transacted"
          }
        },
        "NewImage": {
          "pk": {
            "Value": "transacted"
          }
        },
        "OldImage": null,
        "SequenceNumber": "001798488074940391000",
        "SizeBytes": 100,
        "StreamViewType": "NEW_AND_OLD_IMAGES"
      },
      "EventID": "f42ff91e-3bf9-4fed-b5b8-fa0664927103",
      "EventName": "INSERT",
      "EventSource": "aws:dynamodb",
      "EventVersion": "1.1",
      "UserIdentity": null
    },
    {
      "AwsRegion": "us-east-1",
      "Dynamodb": {
        "ApproximateCreationDateTime": "2026-12-28T20:01:14Z",
        "Keys": {
          "pk": {
            "Value": "kept"
          }
        },
        "NewImage": {
          "data": {
            "Value": "y"
          },
          "pk": {
            "Value": "kept"
          }
        },
        "OldImage": {
          "data": {
            "Value": "x"
          },
          "pk": {
            "Value": "kept"
          }
        },
        "SequenceNumber": "001798488074940397000",
        "SizeBytes": 100,
        "StreamViewType": "NEW_AND_OLD_IMAGES"
      },
      "EventID": "20015e7e-3c40-4cc4-942e-0a048f9cb3bb",
      "EventName": "MODIFY",
      "EventSource": "aws:dynamodb",
      "EventVersion": "1.1",
      "UserIdentity": null
    },
    {
      "AwsRegion": "us-east-1",
      "Dynamodb": {
        "ApproximateCreationDateTime": "2026-12-28T20:01:14Z",
        "Keys": {
          "pk": {
            "Value": "batched"
          }
        },
        "NewImage": {
          "pk": {
            "Value": "batched"
          }
        },
        "OldImage": null,
        "SequenceNumber": "001798488074940652000",
        "SizeBytes": 100,
        "StreamViewType": "NEW_AND_OLD_IMAGES"
      },
      "EventID": "2bba11d2-c356-48f3-8fe6-9834a00815d9",
      "EventName": "INSERT",
      "EventSource": "aws:dynamodb",
      "EventVersion": "1.1",
      "UserIdentity": null
    },
    {
      "AwsRegion": "us-east-1",
      "Dynamodb": {
        "ApproximateCreationDateTime": "2026-12-28T20:01:14Z",
        "Keys": {
          "pk": {
            "Value": "transacted"
          }
        },
        "NewImage": null,
        "OldImage": {
          "pk": {
            "Value": "transacted"
          }
        },
        "SequenceNumber": "001798488074940654000",
        "SizeBytes": 100,
        "StreamViewType": "NEW_AND_OLD_IMAGES"
      },
      "EventID": "ebabdcc2-22e4-4697-8e5d-a42d1be178aa",
      "EventName": "REMOVE",
      "EventSource": "aws:dynamodb",
      "EventVersion": "1.1",
      "UserIdentity": null
    }
  ],
  "ResultMetadata": {}
}