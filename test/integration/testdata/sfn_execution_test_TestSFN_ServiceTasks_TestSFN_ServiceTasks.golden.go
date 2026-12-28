{
  "a callback message that cannot be sent": {
    "Status": "SUCCEEDED",
    "Output": "\"caught\"",
    "Error": "",
    "Cause": ""
  },
  "a function ARN gets the InputPath": {
    "Status": "SUCCEEDED",
    "Output": "{\"got\":{\"w\":2}}",
    "Error": "",
    "Cause": ""
  },
  "a function ARN gets the Parameters": {
    "Status": "SUCCEEDED",
    "Output": "{\"got\":{\"only\":1}}",
    "Error": "",
    "Cause": ""
  },
  "a function ARN of a function that throws without an errorType": {
    "Status": "FAILED",
    "Output": "",
    "Error": "Lambda.Unknown",
    "Cause": "{\"errorMessage\":\"no stock\"}"
  },
  "a function ARN with a missing version": {
    "Status": "SUCCEEDED",
    "Output": "\"caught\"",
    "Error": "",
    "Cause": ""
  },
  "a function that throws while the task waits for its token": {
    "Status": "FAILED",
    "Output": "",
    "Error": "Order.Rejected",
    "Cause": "{\"errorType\":\"Order.Rejected\"}"
  },
  "lambda:invoke of a function that throws": {
    "Status": "FAILED",
    "Output": "",
    "Error": "Order.Rejected",
    "Cause": "{\"errorMessage\":\"no stock\",\"errorType\":\"Order.Rejected\"}"
  },
  "lambda:invoke of a missing function": {
    "Status": "SUCCEEDED",
    "Output": "\"caught\"",
    "Error": "",
    "Cause": ""
  },
  "lambda:invoke of a missing version": {
    "Status": "SUCCEEDED",
    "Output": "\"caught\"",
    "Error": "",
    "Cause": ""
  },
  "lambda:invoke waits for the task token": {
    "Status": "SUCCEEDED",
    "Output": "{\"called\":\"back\"}",
    "Error": "",
    "Cause": ""
  },
  "lambda:invoke wraps the Payload": {
    "Status": "SUCCEEDED",
    "Output": "{\"payload\":{\"got\":{\"v\":1}},\"status\":200}",
    "Error": "",
    "Cause": ""
  },
  "sqs:sendMessage sends the MessageBody object": {
    "Status": "SUCCEEDED",
    "Output": "{\"md5\":\"190ad5fd0596a0629a0aa256937135a3\"}",
    "Error": "",
    "Cause": ""
  },
  "sqs:sendMessage to a missing queue": {
    "Status": "SUCCEEDED",
    "Output": "\"caught\"",
    "Error": "",
    "Cause": ""
  }
}