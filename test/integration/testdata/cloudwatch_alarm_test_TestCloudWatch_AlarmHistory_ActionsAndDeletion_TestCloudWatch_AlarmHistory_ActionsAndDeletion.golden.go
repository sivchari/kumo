[
  {
    "change": "Create",
    "summary": "Alarm \"NAME\" created",
    "type": "ConfigurationUpdate"
  },
  {
    "newState": {
      "stateReason": "breached",
      "stateReasonData": {
        "value": 2
      },
      "stateValue": "ALARM"
    },
    "summary": "Alarm updated from INSUFFICIENT_DATA to ALARM",
    "type": "StateUpdate"
  },
  {
    "actionState": "Succeeded",
    "failed": false,
    "summary": "Successfully executed action TOPIC",
    "type": "Action"
  },
  {
    "actionState": "Failed",
    "failed": true,
    "summary": "Failed to execute action arn:aws:automate:us-east-1:ec2:stop",
    "type": "Action"
  },
  {
    "change": "Delete",
    "summary": "Alarm \"NAME\" deleted",
    "type": "ConfigurationUpdate"
  }
]