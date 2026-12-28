{
  "Catch adds Error and Cause at ResultPath": {
    "Status": "SUCCEEDED",
    "Output": "{\"error\":{\"Cause\":\"not today\",\"Error\":\"Rejected\"},\"n\":3}",
    "Error": "",
    "Cause": ""
  },
  "gives up after MaxAttempts": {
    "Status": "FAILED",
    "Output": "",
    "Error": "Flaky",
    "Cause": "again"
  },
  "heartbeat for a completed task": "TaskTimedOut",
  "heartbeat for an unknown token": "TaskDoesNotExist",
  "succeeds on the retry": {
    "Status": "SUCCEEDED",
    "Output": "{\"done\":true}",
    "Error": "",
    "Cause": ""
  },
  "success for a completed task": "TaskTimedOut",
  "success for an unknown token": "TaskDoesNotExist",
  "success with an output that is not JSON": "InvalidOutput",
  "task input": "{\"job\":1}"
}