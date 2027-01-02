{
  "afterDelete": [],
  "created": {
    "Arn": "arn:aws:batch:us-east-1:000000000000:scheduling-policy/batch-policy-fair",
    "Name": "batch-policy-fair",
    "ResultMetadata": {}
  },
  "deleteAgain": {
    "Status": 400,
    "Code": "ClientException",
    "Message": "arn:aws:batch:us-east-1:000000000000:scheduling-policy/batch-policy-fair does not exist."
  },
  "deleteByName": {
    "Status": 400,
    "Code": "ClientException",
    "Message": "batch-policy-fair does not exist."
  },
  "described": [
    {
      "Arn": "arn:aws:batch:us-east-1:000000000000:scheduling-policy/batch-policy-fair",
      "Name": "batch-policy-fair",
      "FairsharePolicy": {
        "ComputeReservation": 0,
        "ShareDecaySeconds": 3600,
        "ShareDistribution": [
          {
            "ShareIdentifier": "A1*",
            "WeightFactor": 0.0001
          },
          {
            "ShareIdentifier": "B",
            "WeightFactor": 999.9999
          }
        ]
      },
      "Tags": {
        "team": "data"
      }
    },
    {
      "Arn": "arn:aws:batch:us-east-1:000000000000:scheduling-policy/batch-policy-plain",
      "Name": "batch-policy-plain",
      "FairsharePolicy": null,
      "Tags": null
    }
  ],
  "duplicate": {
    "Status": 400,
    "Code": "ClientException",
    "Message": "Scheduling policy batch-policy-fair already exists"
  },
  "listed": [
    "arn:aws:batch:us-east-1:000000000000:scheduling-policy/batch-policy-fair",
    "arn:aws:batch:us-east-1:000000000000:scheduling-policy/batch-policy-plain"
  ],
  "updateGone": {
    "Status": 400,
    "Code": "ClientException",
    "Message": "arn:aws:batch:us-east-1:000000000000:scheduling-policy/batch-policy-fair does not exist."
  },
  "updated": [
    {
      "Arn": "arn:aws:batch:us-east-1:000000000000:scheduling-policy/batch-policy-fair",
      "Name": "batch-policy-fair",
      "FairsharePolicy": {
        "ComputeReservation": 99,
        "ShareDecaySeconds": 0,
        "ShareDistribution": null
      },
      "Tags": {
        "team": "data"
      }
    },
    {
      "Arn": "arn:aws:batch:us-east-1:000000000000:scheduling-policy/batch-policy-plain",
      "Name": "batch-policy-plain",
      "FairsharePolicy": null,
      "Tags": null
    }
  ],
  "used": {
    "Status": 400,
    "Code": "ClientException",
    "Message": "Cannot delete, scheduling policy arn:aws:batch:us-east-1:000000000000:scheduling-policy/batch-policy-fair is used by a job queue"
  }
}