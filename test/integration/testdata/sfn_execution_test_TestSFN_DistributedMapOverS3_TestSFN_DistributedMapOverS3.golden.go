{
  "CSV with given headers, up to MaxItemsPath": [
    "SUCCEEDED",
    "[{\"x\":\"id\",\"y\":\"name\"},{\"x\":\"1\",\"y\":\"a\"}]"
  ],
  "JSON lines": [
    "SUCCEEDED",
    "[{\"n\":1},{\"n\":2}]"
  ],
  "LOAD_AND_FLATTEN is not implemented": [
    "FAILED",
    ""
  ],
  "a failed child has its own file": [
    {
      "out/ID/FAILED_0.json": "[{\"Cause\":\"no\",\"Error\":\"Item.Bad\",\"ExecutionArn\":\"arn:aws:states:us-east-1:000000000000:execution:NAME/M:ID\",\"Input\":\"{\\\"BatchInput\\\":{\\\"tag\\\":\\\"t\\\"},\\\"Items\\\":[{\\\"id\\\":\\\"1\\\",\\\"name\\\":\\\"a\\\"},{\\\"id\\\":\\\"2\\\",\\\"name\\\":\\\"b\\\"}]}\",\"InputDetails\":{\"Included\":true},\"Name\":\"ID\",\"RedriveCount\":0,\"RedriveStatus\":\"REDRIVABLE_BY_MAP_RUN\",\"StartDate\":\"TIME\",\"StateMachineArn\":\"arn:aws:states:us-east-1:000000000000:stateMachine:NAME/M\",\"Status\":\"FAILED\",\"StopDate\":\"TIME\"},{\"Cause\":\"no\",\"Error\":\"Item.Bad\",\"ExecutionArn\":\"arn:aws:states:us-east-1:000000000000:execution:NAME/M:ID\",\"Input\":\"{\\\"BatchInput\\\":{\\\"tag\\\":\\\"t\\\"},\\\"Items\\\":[{\\\"id\\\":\\\"3\\\",\\\"name\\\":\\\"c\\\"}]}\",\"InputDetails\":{\"Included\":true},\"Name\":\"ID\",\"RedriveCount\":0,\"RedriveStatus\":\"REDRIVABLE_BY_MAP_RUN\",\"StartDate\":\"TIME\",\"StateMachineArn\":\"arn:aws:states:us-east-1:000000000000:stateMachine:NAME/M\",\"Status\":\"FAILED\",\"StopDate\":\"TIME\"}]",
      "out/ID/manifest.json": "{\"DestinationBucket\":\"BUCKET\",\"MapRunArn\":\"arn:aws:states:us-east-1:000000000000:mapRun:NAME/M:ID\",\"ResultFiles\":{\"FAILED\":[{\"Key\":\"out/ID/FAILED_0.json\",\"Size\":0}],\"PENDING\":[],\"SUCCEEDED\":[]}}"
    },
    {
      "items": {
        "Aborted": 0,
        "Failed": 3,
        "Pending": 0,
        "ResultsWritten": 0,
        "Running": 0,
        "Succeeded": 0,
        "TimedOut": 0,
        "Total": 3,
        "FailuresNotRedrivable": null,
        "PendingRedrive": null
      },
      "maxConcurrency": 0,
      "status": "SUCCEEDED",
      "toleratedCount": 0,
      "toleratedPercentage": 100
    }
  ],
  "a missing object": [
    "FAILED",
    ""
  ],
  "an ItemBatcher without a limit": [
    "FAILED",
    ""
  ],
  "an ItemReader on an inline Map": [
    "FAILED",
    ""
  ],
  "batched CSV written as JSON": [
    {
      "out/ID/SUCCEEDED_0.json": "[{\"BatchInput\":{\"tag\":\"t\"},\"Items\":[{\"id\":\"1\",\"name\":\"a\"},{\"id\":\"2\",\"name\":\"b\"}]},{\"BatchInput\":{\"tag\":\"t\"},\"Items\":[{\"id\":\"3\",\"name\":\"c\"}]}]",
      "out/ID/manifest.json": "{\"DestinationBucket\":\"BUCKET\",\"MapRunArn\":\"arn:aws:states:us-east-1:000000000000:mapRun:NAME/M:ID\",\"ResultFiles\":{\"FAILED\":[],\"PENDING\":[],\"SUCCEEDED\":[{\"Key\":\"out/ID/SUCCEEDED_0.json\",\"Size\":0}]}}"
    },
    {
      "items": {
        "Aborted": 0,
        "Failed": 0,
        "Pending": 0,
        "ResultsWritten": 0,
        "Running": 0,
        "Succeeded": 3,
        "TimedOut": 0,
        "Total": 3,
        "FailuresNotRedrivable": null,
        "PendingRedrive": null
      },
      "maxConcurrency": 0,
      "status": "SUCCEEDED",
      "toleratedCount": 0,
      "toleratedPercentage": 0
    }
  ],
  "batches limited by bytes": [
    "SUCCEEDED",
    "[{\"BatchInput\":{},\"Items\":[\"aaa\",\"bbb\"]},{\"BatchInput\":{},\"Items\":[\"ccc\"]}]"
  ],
  "child executions, the default": [
    {
      "out/ID/SUCCEEDED_0.json": "[{\"ExecutionArn\":\"arn:aws:states:us-east-1:000000000000:execution:NAME/M:ID\",\"Input\":\"{\\\"BatchInput\\\":{\\\"tag\\\":\\\"t\\\"},\\\"Items\\\":[{\\\"id\\\":\\\"1\\\",\\\"name\\\":\\\"a\\\"},{\\\"id\\\":\\\"2\\\",\\\"name\\\":\\\"b\\\"}]}\",\"InputDetails\":{\"Included\":true},\"Name\":\"ID\",\"Output\":\"{\\\"BatchInput\\\":{\\\"tag\\\":\\\"t\\\"},\\\"Items\\\":[{\\\"id\\\":\\\"1\\\",\\\"name\\\":\\\"a\\\"},{\\\"id\\\":\\\"2\\\",\\\"name\\\":\\\"b\\\"}]}\",\"OutputDetails\":{\"Included\":true},\"RedriveCount\":0,\"RedriveStatus\":\"NOT_REDRIVABLE\",\"RedriveStatusReason\":\"Execution is SUCCEEDED and cannot be redriven\",\"StartDate\":\"TIME\",\"StateMachineArn\":\"arn:aws:states:us-east-1:000000000000:stateMachine:NAME/M\",\"Status\":\"SUCCEEDED\",\"StopDate\":\"TIME\"},{\"ExecutionArn\":\"arn:aws:states:us-east-1:000000000000:execution:NAME/M:ID\",\"Input\":\"{\\\"BatchInput\\\":{\\\"tag\\\":\\\"t\\\"},\\\"Items\\\":[{\\\"id\\\":\\\"3\\\",\\\"name\\\":\\\"c\\\"}]}\",\"InputDetails\":{\"Included\":true},\"Name\":\"ID\",\"Output\":\"{\\\"BatchInput\\\":{\\\"tag\\\":\\\"t\\\"},\\\"Items\\\":[{\\\"id\\\":\\\"3\\\",\\\"name\\\":\\\"c\\\"}]}\",\"OutputDetails\":{\"Included\":true},\"RedriveCount\":0,\"RedriveStatus\":\"NOT_REDRIVABLE\",\"RedriveStatusReason\":\"Execution is SUCCEEDED and cannot be redriven\",\"StartDate\":\"TIME\",\"StateMachineArn\":\"arn:aws:states:us-east-1:000000000000:stateMachine:NAME/M\",\"Status\":\"SUCCEEDED\",\"StopDate\":\"TIME\"}]",
      "out/ID/manifest.json": "{\"DestinationBucket\":\"BUCKET\",\"MapRunArn\":\"arn:aws:states:us-east-1:000000000000:mapRun:NAME/M:ID\",\"ResultFiles\":{\"FAILED\":[],\"PENDING\":[],\"SUCCEEDED\":[{\"Key\":\"out/ID/SUCCEEDED_0.json\",\"Size\":0}]}}"
    },
    {
      "items": {
        "Aborted": 0,
        "Failed": 0,
        "Pending": 0,
        "ResultsWritten": 0,
        "Running": 0,
        "Succeeded": 3,
        "TimedOut": 0,
        "Total": 3,
        "FailuresNotRedrivable": null,
        "PendingRedrive": null
      },
      "maxConcurrency": 0,
      "status": "SUCCEEDED",
      "toleratedCount": 0,
      "toleratedPercentage": 0
    }
  ],
  "flattened JSON lines": [
    {
      "out/ID/SUCCEEDED_0.json": "1\n2\n1\n2\n",
      "out/ID/manifest.json": "{\"DestinationBucket\":\"BUCKET\",\"MapRunArn\":\"arn:aws:states:us-east-1:000000000000:mapRun:NAME/M:ID\",\"ResultFiles\":{\"FAILED\":[],\"PENDING\":[],\"SUCCEEDED\":[{\"Key\":\"out/ID/SUCCEEDED_0.json\",\"Size\":0}]}}"
    },
    {
      "items": {
        "Aborted": 0,
        "Failed": 0,
        "Pending": 0,
        "ResultsWritten": 0,
        "Running": 0,
        "Succeeded": 3,
        "TimedOut": 0,
        "Total": 3,
        "FailuresNotRedrivable": null,
        "PendingRedrive": null
      },
      "maxConcurrency": 0,
      "status": "SUCCEEDED",
      "toleratedCount": 0,
      "toleratedPercentage": 0
    }
  ],
  "objects under a Prefix": [
    "SUCCEEDED",
    "[{\"key\":\"in/a.json\",\"size\":1},{\"key\":\"in/bb.json\",\"size\":2}]"
  ],
  "results in a missing bucket": [
    "FAILED",
    ""
  ]
}