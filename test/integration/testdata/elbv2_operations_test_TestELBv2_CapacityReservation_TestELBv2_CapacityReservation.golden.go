{
  "1 before": {
    "modified": false,
    "units": 0,
    "zones": null
  },
  "2 reserve": "ok, 2 zones",
  "3 reserved": {
    "modified": true,
    "units": 101,
    "zones": [
      "us-east-1a provisioned 50.5",
      "us-east-1b provisioned 50.5"
    ]
  },
  "4 nothing to change": "ValidationError",
  "5 no units": "ValidationError",
  "6 kept": {
    "modified": true,
    "units": 101,
    "zones": [
      "us-east-1a provisioned 50.5",
      "us-east-1b provisioned 50.5"
    ]
  },
  "7 reset": "ok, 0 zones",
  "8 after": {
    "modified": true,
    "units": 0,
    "zones": null
  }
}