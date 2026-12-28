{
  "Choice falls back to Default": {
    "Status": "SUCCEEDED",
    "Output": "{\"took\":\"default\"}",
    "Error": "",
    "Cause": ""
  },
  "Choice takes the first matching rule": {
    "Status": "SUCCEEDED",
    "Output": "{\"took\":\"first\",\"v\":1}",
    "Error": "",
    "Cause": ""
  },
  "Choice without a match or Default fails": {
    "Status": "FAILED",
    "Output": "",
    "Error": "States.NoChoiceMatched",
    "Cause": "(set)"
  },
  "Fail reports Error and Cause": {
    "Status": "FAILED",
    "Output": "",
    "Error": "Order.Rejected",
    "Cause": "no stock"
  },
  "Map applies ItemSelector to each item of ItemsPath": {
    "Status": "SUCCEEDED",
    "Output": "{\"items\":[\"a\",\"b\",\"c\"],\"key\":\"K\",\"out\":[{\"i\":0,\"k\":\"K\",\"v\":\"a\"},{\"i\":1,\"k\":\"K\",\"v\":\"b\"},{\"i\":2,\"k\":\"K\",\"v\":\"c\"}]}",
    "Error": "",
    "Cause": ""
  },
  "Map runs the older Iterator over the whole input": {
    "Status": "SUCCEEDED",
    "Output": "[1,2]",
    "Error": "",
    "Cause": ""
  },
  "Parallel gives each branch the Parameters and keeps the branch order": {
    "Status": "SUCCEEDED",
    "Output": "{\"all\":[1,{\"p\":\"v\"}]}",
    "Error": "",
    "Cause": ""
  },
  "Pass applies InputPath and Parameters, the next state OutputPath": {
    "Status": "SUCCEEDED",
    "Output": "{\"copied\":[1,2],\"nested\":{\"deep\":\"x\"},\"static\":1}",
    "Error": "",
    "Cause": ""
  },
  "Pass places Result at ResultPath": {
    "Status": "SUCCEEDED",
    "Output": "{\"x\":{\"keep\":1,\"y\":{\"ok\":true}},\"z\":2}",
    "Error": "",
    "Cause": ""
  },
  "Retry and Catch do not handle States.Runtime": {
    "Status": "FAILED",
    "Output": "",
    "Error": "States.Runtime",
    "Cause": "(set)"
  },
  "Wait passes its OutputPath on and Succeed filters it": {
    "Status": "SUCCEEDED",
    "Output": "{\"done\":true}",
    "Error": "",
    "Cause": ""
  },
  "a failing branch stops the others and is caught with its cause": {
    "Status": "SUCCEEDED",
    "Output": "1",
    "Error": "",
    "Cause": ""
  },
  "a missing path fails the execution": {
    "Status": "FAILED",
    "Output": "",
    "Error": "States.Runtime",
    "Cause": "(set)"
  },
  "null InputPath empties the input": {
    "Status": "SUCCEEDED",
    "Output": "{}",
    "Error": "",
    "Cause": ""
  },
  "null ResultPath keeps the input": {
    "Status": "SUCCEEDED",
    "Output": "{\"k\": 1}",
    "Error": "",
    "Cause": ""
  }
}