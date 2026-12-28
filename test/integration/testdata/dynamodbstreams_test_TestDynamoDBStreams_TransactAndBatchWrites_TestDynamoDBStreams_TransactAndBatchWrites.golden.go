{
  "NextShardIterator": "eyJzdHJlYW1Bcm4iOiJhcm46YXdzOmR5bmFtb2RiOnVzLWVhc3QtMTowMDAwMDAwMDAwMDA6dGFibGUvdGVzdC1zdHJlYW1zLXRyYW5zYWN0aW9ucy9zdHJlYW0vMjAyNi0xMi0yOFQyMDo1ODo1My45ODciLCJzaGFyZElkIjoic2hhcmRJZC0xMTExNzkyNDk0MzIxMjQ0NjM1Ni1kNjU5MjI4OCIsImZyb20iOnsiU2VxdWVuY2VOdW1iZXIiOiIwMDE3OTg0OTE1MzM5OTA2NjAwMDAiLCJJbmNsdXNpdmUiOmZhbHNlfSwiZXhwaXJlc0F0IjoiMjAyNi0xMi0yOVQwNjoxMzo1My45OTIzNTQrMDk6MDAifQ==",
  "Records": [
    {
      "AwsRegion": "us-east-1",
      "Dynamodb": {
        "ApproximateCreationDateTime": "2026-12-28T20:58:53Z",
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
        "SequenceNumber": "001798491533989674000",
        "SizeBytes": 17,
        "StreamViewType": "NEW_AND_OLD_IMAGES"
      },
      "EventID": "e556f7da-50cb-4e07-9115-e0424d63024e",
      "EventName": "INSERT",
      "EventSource": "aws:dynamodb",
      "EventVersion": "1.1",
      "UserIdentity": null
    },
    {
      "AwsRegion": "us-east-1",
      "Dynamodb": {
        "ApproximateCreationDateTime": "2026-12-28T20:58:53Z",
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
        "SequenceNumber": "001798491533990408000",
        "SizeBytes": 24,
        "StreamViewType": "NEW_AND_OLD_IMAGES"
      },
      "EventID": "1f02c7da-d01b-4f25-95d9-baa877938858",
      "EventName": "INSERT",
      "EventSource": "aws:dynamodb",
      "EventVersion": "1.1",
      "UserIdentity": null
    },
    {
      "AwsRegion": "us-east-1",
      "Dynamodb": {
        "ApproximateCreationDateTime": "2026-12-28T20:58:53Z",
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
        "SequenceNumber": "001798491533990415000",
        "SizeBytes": 28,
        "StreamViewType": "NEW_AND_OLD_IMAGES"
      },
      "EventID": "19f812c7-ec04-4fb8-b4fc-5a965a84d5d8",
      "EventName": "MODIFY",
      "EventSource": "aws:dynamodb",
      "EventVersion": "1.1",
      "UserIdentity": null
    },
    {
      "AwsRegion": "us-east-1",
      "Dynamodb": {
        "ApproximateCreationDateTime": "2026-12-28T20:58:53Z",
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
        "SequenceNumber": "001798491533990656000",
        "SizeBytes": 18,
        "StreamViewType": "NEW_AND_OLD_IMAGES"
      },
      "EventID": "432b5d05-f94a-4348-bea6-448c13443d75",
      "EventName": "INSERT",
      "EventSource": "aws:dynamodb",
      "EventVersion": "1.1",
      "UserIdentity": null
    },
    {
      "AwsRegion": "us-east-1",
      "Dynamodb": {
        "ApproximateCreationDateTime": "2026-12-28T20:58:53Z",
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
        "SequenceNumber": "001798491533990660000",
        "SizeBytes": 24,
        "StreamViewType": "NEW_AND_OLD_IMAGES"
      },
      "EventID": "8f5d7a7b-80fd-4a6e-8f57-38f0b92bfdc3",
      "EventName": "REMOVE",
      "EventSource": "aws:dynamodb",
      "EventVersion": "1.1",
      "UserIdentity": null
    }
  ],
  "ResultMetadata": {}
}