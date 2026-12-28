{
  "a failed child fails the task": {
    "Status": "SUCCEEDED",
    "Output": "\"caught\"",
    "Error": "",
    "Cause": ""
  },
  "executions of a machine that starts itself": 6,
  "startExecution.sync": [
    "SUCCEEDED",
    "\"{\\\"a\\\":1}\""
  ],
  "startExecution.sync:2": [
    "SUCCEEDED",
    "{\"a\":1}"
  ],
  "the child has the Name and Input": {
    "Status": "SUCCEEDED",
    "Output": "{\"a\":2}",
    "Error": "",
    "Cause": ""
  },
  "without .sync the output names the child": [
    "SUCCEEDED",
    true
  ]
}