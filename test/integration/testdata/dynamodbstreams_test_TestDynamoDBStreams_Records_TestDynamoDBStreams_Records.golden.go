{
  "NextShardIterator": "YXJuOmF3czpkeW5hbW9kYjp1cy1lYXN0LTE6MDAwMDAwMDAwMDAwOnRhYmxlL3Rlc3Qtc3RyZWFtcy1yZWNvcmRzL3N0cmVhbS8yMDI2LTEyLTI5VDAzOjU0OjIxLjkwOTpzaGFyZElkLTAwMDAwMDAwMDAwMDo0OjE3OTg0ODQwNjE5MTIwMzUwMDA=",
  "Records": [
    {
      "AwsRegion": "us-east-1",
      "Dynamodb": {
        "ApproximateCreationDateTime": "2026-12-28T18:54:21Z",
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
        "SequenceNumber": "000000000000000000003",
        "SizeBytes": 100,
        "StreamViewType": "NEW_AND_OLD_IMAGES"
      },
      "EventID": "fbf461c6-e5ff-4ff6-8a92-dd99b52a4f64",
      "EventName": "INSERT",
      "EventSource": "aws:dynamodb",
      "EventVersion": "1.1",
      "UserIdentity": null
    },
    {
      "AwsRegion": "us-east-1",
      "Dynamodb": {
        "ApproximateCreationDateTime": "2026-12-28T18:54:21Z",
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
        "SequenceNumber": "000000000000000000004",
        "SizeBytes": 100,
        "StreamViewType": "NEW_AND_OLD_IMAGES"
      },
      "EventID": "ae62a13c-7587-4ea1-b139-52d2d0537024",
      "EventName": "MODIFY",
      "EventSource": "aws:dynamodb",
      "EventVersion": "1.1",
      "UserIdentity": null
    },
    {
      "AwsRegion": "us-east-1",
      "Dynamodb": {
        "ApproximateCreationDateTime": "2026-12-28T18:54:21Z",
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
        "SequenceNumber": "000000000000000000005",
        "SizeBytes": 100,
        "StreamViewType": "NEW_AND_OLD_IMAGES"
      },
      "EventID": "7edbd4fb-ca32-4b64-95f0-28e39dc0a381",
      "EventName": "MODIFY",
      "EventSource": "aws:dynamodb",
      "EventVersion": "1.1",
      "UserIdentity": null
    },
    {
      "AwsRegion": "us-east-1",
      "Dynamodb": {
        "ApproximateCreationDateTime": "2026-12-28T18:54:21Z",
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
        "SequenceNumber": "000000000000000000006",
        "SizeBytes": 100,
        "StreamViewType": "NEW_AND_OLD_IMAGES"
      },
      "EventID": "b7ba1a9c-46d3-42b9-bf07-0ba7db29f29d",
      "EventName": "REMOVE",
      "EventSource": "aws:dynamodb",
      "EventVersion": "1.1",
      "UserIdentity": null
    }
  ],
  "ResultMetadata": {}
}