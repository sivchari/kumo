{
  "Choice falls back to Default": {
    "Status": "SUCCEEDED",
    "Output": "{\"took\":\"default\"}",
    "Error": "",
    "Cause": ""
  },
  "Choice reads an input that is not an object": {
    "Status": "SUCCEEDED",
    "Output": "7",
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
  "Fail builds Error and Cause with intrinsic functions": {
    "Status": "FAILED",
    "Output": "",
    "Error": "Order.Rejected",
    "Cause": "{\"stock\":0}"
  },
  "Fail reports Error and Cause": {
    "Status": "FAILED",
    "Output": "",
    "Error": "Order.Rejected",
    "Cause": "no stock"
  },
  "Fail takes ErrorPath and CausePath from its input": {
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
  "Map takes the older Parameters for its ItemSelector": {
    "Status": "SUCCEEDED",
    "Output": "[{\"k\":\"K\",\"v\":1},{\"k\":\"K\",\"v\":2}]",
    "Error": "",
    "Cause": ""
  },
  "Parallel gives each branch the Parameters and keeps the branch order": {
    "Status": "SUCCEEDED",
    "Output": "{\"all\":[1,{\"p\":\"v\"}]}",
    "Error": "",
    "Cause": ""
  },
  "Parameters are resolved inside arrays": {
    "Status": "SUCCEEDED",
    "Output": "{\"l\":[{\"a\":1},[{\"b\":1}],\"s\"]}",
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
  "Paths select by bracket name, index, slice and wildcard": {
    "Status": "SUCCEEDED",
    "Output": "{\"dotted\":2,\"flat\":[1,2,3],\"ids\":[\"a\",\"b\"],\"last\":30,\"name\":1,\"second\":20,\"tail\":[20,30],\"values\":[2]}",
    "Error": "",
    "Cause": ""
  },
  "ResultPath adds to the raw input, not to what InputPath selected": {
    "Status": "SUCCEEDED",
    "Output": "{\"a\":{\"b\":2},\"keep\":3,\"parallel\":[{\"b\":2}],\"pass\":1}",
    "Error": "",
    "Cause": ""
  },
  "ResultPath takes an index and a bracket name": {
    "Status": "SUCCEEDED",
    "Output": "[{\"id\":1},{\"id\":2,\"was seen\":true}]",
    "Error": "",
    "Cause": ""
  },
  "Retry and Catch do not handle States.Runtime": {
    "Status": "FAILED",
    "Output": "",
    "Error": "States.Runtime",
    "Cause": "(set)"
  },
  "States.Runtime inside a branch is not caught": {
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
  "a failing intrinsic function can be caught": {
    "Status": "SUCCEEDED",
    "Output": "\"caught\"",
    "Error": "",
    "Cause": ""
  },
  "a missing path fails the execution": {
    "Status": "FAILED",
    "Output": "",
    "Error": "States.Runtime",
    "Cause": "(set)"
  },
  "intrinsic functions build values": {
    "Status": "SUCCEEDED",
    "Output": "{\"array\":[\"a\",1,null,true,\"kumo\"],\"contains\":true,\"decoded\":\"kumo\",\"encoded\":\"a3Vtbw==\",\"format\":\"'kumo' has 4 {items}\",\"hash\":\"2be7a151e93b9c2f5f1bb63e50c362e1f67b7ecf10267beb983517571b84d743\",\"item\":2,\"md5\":\"3dd1b0e7b9e45db8eb61802d70f75fe7\",\"merged\":{\"\\u003ck\\u003e\":1,\"n\":20},\"only\":5,\"parsed\":{\"n\":20},\"partition\":[[1,2],[3,2]],\"range\":[1,4,7],\"sha1\":\"ec4a1050ab349a9d7ed3d74320ddb221194e34a0\",\"split\":[\"a\",\"b\",\"c\"],\"sum\":110,\"text\":\"{\\\"\\u003ck\\u003e\\\":1,\\\"n\\\":0}\",\"unique\":[1,2,3]}",
    "Error": "",
    "Cause": ""
  },
  "large integers keep their digits": {
    "Status": "SUCCEEDED",
    "Output": "{\"id\":9007199254740993,\"out\":{\"id\":9007199254740993,\"static\":12345678901234567890}}",
    "Error": "",
    "Cause": ""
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
  },
  "paths read the Context object": {
    "Status": "SUCCEEDED",
    "Output": "{\"input\":{\"list\":[1,2]},\"items\":[1,2],\"retries\":0,\"state\":\"P\"}",
    "Error": "",
    "Cause": ""
  }
}