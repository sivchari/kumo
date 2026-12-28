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
    "out/result.json",
    "[{\"BatchInput\":{\"tag\":\"t\"},\"Items\":[{\"id\":\"1\",\"name\":\"a\"},{\"id\":\"2\",\"name\":\"b\"}]},{\"BatchInput\":{\"tag\":\"t\"},\"Items\":[{\"id\":\"3\",\"name\":\"c\"}]}]",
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
  "flattened JSON lines": [
    "out/result.json",
    "1\n2\n1\n2\n",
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