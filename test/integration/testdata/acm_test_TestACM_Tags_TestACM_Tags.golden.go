[
  {
    "Step": "1 requested",
    "Tags": [
      {
        "Key": "env",
        "Value": "prod"
      },
      {
        "Key": "team",
        "Value": "web"
      }
    ]
  },
  {
    "Step": "2 imported",
    "Tags": [
      {
        "Key": "env",
        "Value": "prod"
      },
      {
        "Key": "team",
        "Value": "web"
      }
    ]
  },
  {
    "Step": "3 added",
    "Tags": [
      {
        "Key": "env",
        "Value": "stage"
      },
      {
        "Key": "team",
        "Value": "web"
      },
      {
        "Key": "owner",
        "Value": "bob"
      }
    ]
  },
  {
    "Step": "4 removed",
    "Tags": [
      {
        "Key": "env",
        "Value": "stage"
      }
    ]
  },
  {
    "Step": "5 removal with an invalid tag",
    "Error": {
      "Code": "ValidationException",
      "HTTPStatus": 400
    },
    "Tags": [
      {
        "Key": "env",
        "Value": "stage"
      }
    ]
  }
]