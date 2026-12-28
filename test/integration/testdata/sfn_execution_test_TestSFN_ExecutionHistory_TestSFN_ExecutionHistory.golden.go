{
  "events": [
    {
      "ExecutionStartedEventDetails": {
        "Input": "{\"items\": [1]}",
        "InputDetails": {
          "Truncated": false
        },
        "RoleArn": "arn:aws:iam::000000000000:role/test-role",
        "StateMachineAliasArn": null,
        "StateMachineVersionArn": null
      },
      "Id": 1,
      "PreviousEventId": 0,
      "Type": "ExecutionStarted"
    },
    {
      "Id": 2,
      "PreviousEventId": 1,
      "StateEnteredEventDetails": {
        "Input": "{\"items\": [1]}",
        "InputDetails": {
          "Truncated": false
        },
        "Name": "P"
      },
      "Type": "PassStateEntered"
    },
    {
      "Id": 3,
      "PreviousEventId": 2,
      "StateExitedEventDetails": {
        "AssignedVariables": null,
        "AssignedVariablesDetails": null,
        "Name": "P",
        "Output": "{\"items\": [1]}",
        "OutputDetails": {
          "Truncated": false
        }
      },
      "Type": "PassStateExited"
    },
    {
      "Id": 4,
      "PreviousEventId": 3,
      "StateEnteredEventDetails": {
        "Input": "{\"items\": [1]}",
        "InputDetails": {
          "Truncated": false
        },
        "Name": "M"
      },
      "Type": "MapStateEntered"
    },
    {
      "Id": 5,
      "MapStateStartedEventDetails": {
        "Length": 1
      },
      "PreviousEventId": 4,
      "Type": "MapStateStarted"
    },
    {
      "Id": 6,
      "MapIterationStartedEventDetails": {
        "Index": 0,
        "Name": "M"
      },
      "PreviousEventId": 5,
      "Type": "MapIterationStarted"
    },
    {
      "Id": 7,
      "PreviousEventId": 6,
      "StateEnteredEventDetails": {
        "Input": "1",
        "InputDetails": {
          "Truncated": false
        },
        "Name": "I"
      },
      "Type": "SucceedStateEntered"
    },
    {
      "Id": 8,
      "PreviousEventId": 7,
      "StateExitedEventDetails": {
        "AssignedVariables": null,
        "AssignedVariablesDetails": null,
        "Name": "I",
        "Output": "1",
        "OutputDetails": {
          "Truncated": false
        }
      },
      "Type": "SucceedStateExited"
    },
    {
      "Id": 9,
      "MapIterationSucceededEventDetails": {
        "Index": 0,
        "Name": "M"
      },
      "PreviousEventId": 8,
      "Type": "MapIterationSucceeded"
    },
    {
      "Id": 10,
      "PreviousEventId": 9,
      "Type": "MapStateSucceeded"
    },
    {
      "Id": 11,
      "PreviousEventId": 10,
      "StateExitedEventDetails": {
        "AssignedVariables": null,
        "AssignedVariablesDetails": null,
        "Name": "M",
        "Output": "{\"items\":[1],\"mapped\":[1]}",
        "OutputDetails": {
          "Truncated": false
        }
      },
      "Type": "MapStateExited"
    },
    {
      "Id": 12,
      "PreviousEventId": 11,
      "StateEnteredEventDetails": {
        "Input": "{\"items\":[1],\"mapped\":[1]}",
        "InputDetails": {
          "Truncated": false
        },
        "Name": "R"
      },
      "Type": "ParallelStateEntered"
    },
    {
      "Id": 13,
      "PreviousEventId": 12,
      "Type": "ParallelStateStarted"
    },
    {
      "Id": 14,
      "PreviousEventId": 13,
      "StateEnteredEventDetails": {
        "Input": "{\"items\":[1],\"mapped\":[1]}",
        "InputDetails": {
          "Truncated": false
        },
        "Name": "B"
      },
      "Type": "WaitStateEntered"
    },
    {
      "Id": 15,
      "PreviousEventId": 14,
      "StateExitedEventDetails": {
        "AssignedVariables": null,
        "AssignedVariablesDetails": null,
        "Name": "B",
        "Output": "{\"items\":[1],\"mapped\":[1]}",
        "OutputDetails": {
          "Truncated": false
        }
      },
      "Type": "WaitStateExited"
    },
    {
      "Id": 16,
      "PreviousEventId": 15,
      "Type": "ParallelStateSucceeded"
    },
    {
      "Id": 17,
      "PreviousEventId": 16,
      "StateExitedEventDetails": {
        "AssignedVariables": null,
        "AssignedVariablesDetails": null,
        "Name": "R",
        "Output": "{\"both\":[{\"items\":[1],\"mapped\":[1]}],\"items\":[1],\"mapped\":[1]}",
        "OutputDetails": {
          "Truncated": false
        }
      },
      "Type": "ParallelStateExited"
    },
    {
      "Id": 18,
      "PreviousEventId": 17,
      "StateEnteredEventDetails": {
        "Input": "{\"both\":[{\"items\":[1],\"mapped\":[1]}],\"items\":[1],\"mapped\":[1]}",
        "InputDetails": {
          "Truncated": false
        },
        "Name": "C"
      },
      "Type": "ChoiceStateEntered"
    },
    {
      "Id": 19,
      "PreviousEventId": 18,
      "StateExitedEventDetails": {
        "AssignedVariables": null,
        "AssignedVariablesDetails": null,
        "Name": "C",
        "Output": "{\"both\":[{\"items\":[1],\"mapped\":[1]}],\"items\":[1],\"mapped\":[1]}",
        "OutputDetails": {
          "Truncated": false
        }
      },
      "Type": "ChoiceStateExited"
    },
    {
      "Id": 20,
      "PreviousEventId": 19,
      "StateEnteredEventDetails": {
        "Input": "{\"both\":[{\"items\":[1],\"mapped\":[1]}],\"items\":[1],\"mapped\":[1]}",
        "InputDetails": {
          "Truncated": false
        },
        "Name": "T"
      },
      "Type": "TaskStateEntered"
    },
    {
      "Id": 21,
      "PreviousEventId": 20,
      "TaskScheduledEventDetails": {
        "HeartbeatInSeconds": null,
        "Parameters": "{\"FunctionName\":\"\u003cfunction\u003e\",\"Payload\":{\"v\":1}}",
        "Region": "us-east-1",
        "Resource": "invoke",
        "ResourceType": "lambda",
        "TaskCredentials": null,
        "TimeoutInSeconds": null
      },
      "Type": "TaskScheduled"
    },
    {
      "Id": 22,
      "PreviousEventId": 21,
      "TaskStartedEventDetails": {
        "Resource": "invoke",
        "ResourceType": "lambda"
      },
      "Type": "TaskStarted"
    },
    {
      "Id": 23,
      "PreviousEventId": 22,
      "TaskSucceededEventDetails": {
        "Output": "{\"Payload\":{\"got\":{\"v\":1}},\"StatusCode\":200}",
        "OutputDetails": {
          "Truncated": false
        },
        "Resource": "invoke",
        "ResourceType": "lambda"
      },
      "Type": "TaskSucceeded"
    },
    {
      "Id": 24,
      "PreviousEventId": 23,
      "StateExitedEventDetails": {
        "AssignedVariables": null,
        "AssignedVariablesDetails": null,
        "Name": "T",
        "Output": "{\"both\":[{\"items\":[1],\"mapped\":[1]}],\"invoked\":{\"Payload\":{\"got\":{\"v\":1}},\"StatusCode\":200},\"items\":[1],\"mapped\":[1]}",
        "OutputDetails": {
          "Truncated": false
        }
      },
      "Type": "TaskStateExited"
    },
    {
      "Id": 25,
      "PreviousEventId": 24,
      "StateEnteredEventDetails": {
        "Input": "{\"both\":[{\"items\":[1],\"mapped\":[1]}],\"invoked\":{\"Payload\":{\"got\":{\"v\":1}},\"StatusCode\":200},\"items\":[1],\"mapped\":[1]}",
        "InputDetails": {
          "Truncated": false
        },
        "Name": "F"
      },
      "Type": "TaskStateEntered"
    },
    {
      "Id": 26,
      "LambdaFunctionScheduledEventDetails": {
        "Input": "{\"Throw\":{\"errorType\":\"Order.Rejected\"}}",
        "InputDetails": {
          "Truncated": false
        },
        "Resource": "arn:aws:lambda:us-east-1:000000000000:function:\u003cfunction\u003e",
        "TaskCredentials": null,
        "TimeoutInSeconds": null
      },
      "PreviousEventId": 25,
      "Type": "LambdaFunctionScheduled"
    },
    {
      "Id": 27,
      "PreviousEventId": 26,
      "Type": "LambdaFunctionStarted"
    },
    {
      "Id": 28,
      "LambdaFunctionFailedEventDetails": {
        "Cause": "{\"errorType\":\"Order.Rejected\"}",
        "Error": "Order.Rejected"
      },
      "PreviousEventId": 27,
      "Type": "LambdaFunctionFailed"
    },
    {
      "Id": 29,
      "PreviousEventId": 28,
      "StateExitedEventDetails": {
        "AssignedVariables": null,
        "AssignedVariablesDetails": null,
        "Name": "F",
        "Output": "{\"both\":[{\"items\":[1],\"mapped\":[1]}],\"invoked\":{\"Payload\":{\"got\":{\"v\":1}},\"StatusCode\":200},\"items\":[1],\"mapped\":[1],\"thrown\":{\"Cause\":\"{\\\"errorType\\\":\\\"Order.Rejected\\\"}\",\"Error\":\"Order.Rejected\"}}",
        "OutputDetails": {
          "Truncated": false
        }
      },
      "Type": "TaskStateExited"
    },
    {
      "Id": 30,
      "PreviousEventId": 29,
      "StateEnteredEventDetails": {
        "Input": "{\"both\":[{\"items\":[1],\"mapped\":[1]}],\"invoked\":{\"Payload\":{\"got\":{\"v\":1}},\"StatusCode\":200},\"items\":[1],\"mapped\":[1],\"thrown\":{\"Cause\":\"{\\\"errorType\\\":\\\"Order.Rejected\\\"}\",\"Error\":\"Order.Rejected\"}}",
        "InputDetails": {
          "Truncated": false
        },
        "Name": "A"
      },
      "Type": "TaskStateEntered"
    },
    {
      "ActivityScheduledEventDetails": {
        "HeartbeatInSeconds": 30,
        "Input": "{\"job\":1}",
        "InputDetails": {
          "Truncated": false
        },
        "Resource": "\u003cworked\u003e",
        "TimeoutInSeconds": 60
      },
      "Id": 31,
      "PreviousEventId": 30,
      "Type": "ActivityScheduled"
    },
    {
      "ActivityStartedEventDetails": {
        "WorkerName": "w1"
      },
      "Id": 32,
      "PreviousEventId": 31,
      "Type": "ActivityStarted"
    },
    {
      "ActivitySucceededEventDetails": {
        "Output": "{\"ok\":true}",
        "OutputDetails": {
          "Truncated": false
        }
      },
      "Id": 33,
      "PreviousEventId": 32,
      "Type": "ActivitySucceeded"
    },
    {
      "Id": 34,
      "PreviousEventId": 33,
      "StateExitedEventDetails": {
        "AssignedVariables": null,
        "AssignedVariablesDetails": null,
        "Name": "A",
        "Output": "{\"both\":[{\"items\":[1],\"mapped\":[1]}],\"invoked\":{\"Payload\":{\"got\":{\"v\":1}},\"StatusCode\":200},\"items\":[1],\"mapped\":[1],\"thrown\":{\"Cause\":\"{\\\"errorType\\\":\\\"Order.Rejected\\\"}\",\"Error\":\"Order.Rejected\"},\"worked\":{\"ok\":true}}",
        "OutputDetails": {
          "Truncated": false
        }
      },
      "Type": "TaskStateExited"
    },
    {
      "Id": 35,
      "PreviousEventId": 34,
      "StateEnteredEventDetails": {
        "Input": "{\"both\":[{\"items\":[1],\"mapped\":[1]}],\"invoked\":{\"Payload\":{\"got\":{\"v\":1}},\"StatusCode\":200},\"items\":[1],\"mapped\":[1],\"thrown\":{\"Cause\":\"{\\\"errorType\\\":\\\"Order.Rejected\\\"}\",\"Error\":\"Order.Rejected\"},\"worked\":{\"ok\":true}}",
        "InputDetails": {
          "Truncated": false
        },
        "Name": "G"
      },
      "Type": "TaskStateEntered"
    },
    {
      "ActivityScheduledEventDetails": {
        "HeartbeatInSeconds": null,
        "Input": "{\"both\":[{\"items\":[1],\"mapped\":[1]}],\"invoked\":{\"Payload\":{\"got\":{\"v\":1}},\"StatusCode\":200},\"items\":[1],\"mapped\":[1],\"thrown\":{\"Cause\":\"{\\\"errorType\\\":\\\"Order.Rejected\\\"}\",\"Error\":\"Order.Rejected\"},\"worked\":{\"ok\":true}}",
        "InputDetails": {
          "Truncated": false
        },
        "Resource": "\u003cignored\u003e",
        "TimeoutInSeconds": 1
      },
      "Id": 36,
      "PreviousEventId": 35,
      "Type": "ActivityScheduled"
    },
    {
      "ActivityTimedOutEventDetails": {
        "Cause": "state \"G\": task execution exceeded TimeoutSeconds",
        "Error": "States.Timeout"
      },
      "Id": 37,
      "PreviousEventId": 36,
      "Type": "ActivityTimedOut"
    },
    {
      "Id": 38,
      "PreviousEventId": 37,
      "StateExitedEventDetails": {
        "AssignedVariables": null,
        "AssignedVariablesDetails": null,
        "Name": "G",
        "Output": "{\"Cause\":\"state \\\"G\\\": task execution exceeded TimeoutSeconds\",\"Error\":\"States.Timeout\"}",
        "OutputDetails": {
          "Truncated": false
        }
      },
      "Type": "TaskStateExited"
    },
    {
      "Id": 39,
      "PreviousEventId": 38,
      "StateEnteredEventDetails": {
        "Input": "{\"Cause\":\"state \\\"G\\\": task execution exceeded TimeoutSeconds\",\"Error\":\"States.Timeout\"}",
        "InputDetails": {
          "Truncated": false
        },
        "Name": "E"
      },
      "Type": "FailStateEntered"
    },
    {
      "ExecutionFailedEventDetails": {
        "Cause": null,
        "Error": "Gave.Up"
      },
      "Id": 40,
      "PreviousEventId": 39,
      "Type": "ExecutionFailed"
    }
  ],
  "without execution data": [
    {
      "ExecutionStartedEventDetails": {
        "Input": null,
        "InputDetails": {
          "Truncated": false
        },
        "RoleArn": "arn:aws:iam::000000000000:role/test-role",
        "StateMachineAliasArn": null,
        "StateMachineVersionArn": null
      },
      "Id": 1,
      "PreviousEventId": 0,
      "Type": "ExecutionStarted"
    },
    {
      "Id": 2,
      "PreviousEventId": 1,
      "StateEnteredEventDetails": {
        "Input": null,
        "InputDetails": {
          "Truncated": false
        },
        "Name": "P"
      },
      "Type": "PassStateEntered"
    },
    {
      "Id": 3,
      "PreviousEventId": 2,
      "StateExitedEventDetails": {
        "AssignedVariables": null,
        "AssignedVariablesDetails": null,
        "Name": "P",
        "Output": null,
        "OutputDetails": {
          "Truncated": false
        }
      },
      "Type": "PassStateExited"
    }
  ]
}