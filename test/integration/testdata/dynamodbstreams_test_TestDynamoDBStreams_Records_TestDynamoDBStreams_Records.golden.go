{
  "NextShardIterator": "eyJzdHJlYW1Bcm4iOiJhcm46YXdzOmR5bmFtb2RiOnVzLWVhc3QtMTowMDAwMDAwMDAwMDA6dGFibGUvdGVzdC1zdHJlYW1zLXJlY29yZHMvc3RyZWFtLzIwMjYtMTItMjhUMjA6NTg6NTQuMDA0Iiwic2hhcmRJZCI6InNoYXJkSWQtMTQyMjYxNzI5Nzk2NjU3Njg2MjItOTliMmJmMjYiLCJmcm9tIjp7IlNlcXVlbmNlTnVtYmVyIjoiMDAxNzk4NDkxNTM0MDEwNDc1MDAwIiwiSW5jbHVzaXZlIjpmYWxzZX0sImV4cGlyZXNBdCI6IjIwMjYtMTItMjlUMDY6MTM6NTQuMDE0MTA1KzA5OjAwIn0=",
  "Records": [
    {
      "AwsRegion": "us-east-1",
      "Dynamodb": {
        "ApproximateCreationDateTime": "2026-12-28T20:58:54Z",
        "Keys": {
          "pk": {
            "Value": "a"
          }
        },
        "NewImage": {
          "data": {
            "Value": {
              "list": {
                "Value": [
                  {
                    "Value": "1"
                  }
                ]
              }
            }
          },
          "pk": {
            "Value": "a"
          }
        },
        "OldImage": null,
        "SequenceNumber": "001798491534006559000",
        "SizeBytes": 24,
        "StreamViewType": "NEW_AND_OLD_IMAGES"
      },
      "EventID": "1a44a325-308e-49f4-a7e1-9fe10c86924d",
      "EventName": "INSERT",
      "EventSource": "aws:dynamodb",
      "EventVersion": "1.1",
      "UserIdentity": null
    },
    {
      "AwsRegion": "us-east-1",
      "Dynamodb": {
        "ApproximateCreationDateTime": "2026-12-28T20:58:54Z",
        "Keys": {
          "pk": {
            "Value": "a"
          }
        },
        "NewImage": {
          "data": {
            "Value": "replaced"
          },
          "pk": {
            "Value": "a"
          }
        },
        "OldImage": {
          "data": {
            "Value": {
              "list": {
                "Value": [
                  {
                    "Value": "1"
                  }
                ]
              }
            }
          },
          "pk": {
            "Value": "a"
          }
        },
        "SequenceNumber": "001798491534008387000",
        "SizeBytes": 39,
        "StreamViewType": "NEW_AND_OLD_IMAGES"
      },
      "EventID": "6b858807-cfc3-47b9-8534-309816e1ecb9",
      "EventName": "MODIFY",
      "EventSource": "aws:dynamodb",
      "EventVersion": "1.1",
      "UserIdentity": null
    },
    {
      "AwsRegion": "us-east-1",
      "Dynamodb": {
        "ApproximateCreationDateTime": "2026-12-28T20:58:54Z",
        "Keys": {
          "pk": {
            "Value": "a"
          }
        },
        "NewImage": {
          "data": {
            "Value": "replaced"
          },
          "note": {
            "Value": "updated"
          },
          "pk": {
            "Value": "a"
          }
        },
        "OldImage": {
          "data": {
            "Value": "replaced"
          },
          "pk": {
            "Value": "a"
          }
        },
        "SequenceNumber": "001798491534009425000",
        "SizeBytes": 44,
        "StreamViewType": "NEW_AND_OLD_IMAGES"
      },
      "EventID": "bcb5d682-2111-4eee-bd5a-17b6dc050df6",
      "EventName": "MODIFY",
      "EventSource": "aws:dynamodb",
      "EventVersion": "1.1",
      "UserIdentity": null
    },
    {
      "AwsRegion": "us-east-1",
      "Dynamodb": {
        "ApproximateCreationDateTime": "2026-12-28T20:58:54Z",
        "Keys": {
          "pk": {
            "Value": "a"
          }
        },
        "NewImage": null,
        "OldImage": {
          "data": {
            "Value": "replaced"
          },
          "note": {
            "Value": "updated"
          },
          "pk": {
            "Value": "a"
          }
        },
        "SequenceNumber": "001798491534010475000",
        "SizeBytes": 29,
        "StreamViewType": "NEW_AND_OLD_IMAGES"
      },
      "EventID": "ca1802ea-eb18-4e93-9c72-767aac0f6b13",
      "EventName": "REMOVE",
      "EventSource": "aws:dynamodb",
      "EventVersion": "1.1",
      "UserIdentity": null
    }
  ],
  "ResultMetadata": {}
}