{
  "Map Runs of an inline Map": 0,
  "count exceeded": [
    {
      "Status": "FAILED",
      "Output": "",
      "Error": "States.ExceedToleratedFailureThreshold",
      "Cause": "(set)"
    },
    {
      "items": {
        "Aborted": 0,
        "Failed": 1,
        "Pending": 0,
        "ResultsWritten": 0,
        "Running": 0,
        "Succeeded": 3,
        "TimedOut": 0,
        "Total": 4,
        "FailuresNotRedrivable": null,
        "PendingRedrive": null
      },
      "maxConcurrency": 0,
      "status": "FAILED",
      "toleratedCount": 0,
      "toleratedPercentage": 0
    }
  ],
  "count reached": [
    {
      "Status": "SUCCEEDED",
      "Output": "[{\"n\":1},{\"n\":2},null,{\"n\":4}]",
      "Error": "",
      "Cause": ""
    },
    {
      "items": {
        "Aborted": 0,
        "Failed": 1,
        "Pending": 0,
        "ResultsWritten": 0,
        "Running": 0,
        "Succeeded": 3,
        "TimedOut": 0,
        "Total": 4,
        "FailuresNotRedrivable": null,
        "PendingRedrive": null
      },
      "maxConcurrency": 0,
      "status": "SUCCEEDED",
      "toleratedCount": 1,
      "toleratedPercentage": 0
    }
  ],
  "more items failed than batches": "States.ExceedToleratedFailureThreshold",
  "no tolerance": "FAILED",
  "percentage exceeded": [
    {
      "Status": "FAILED",
      "Output": "",
      "Error": "States.ExceedToleratedFailureThreshold",
      "Cause": "(set)"
    },
    {
      "items": {
        "Aborted": 0,
        "Failed": 1,
        "Pending": 0,
        "ResultsWritten": 0,
        "Running": 0,
        "Succeeded": 3,
        "TimedOut": 0,
        "Total": 4,
        "FailuresNotRedrivable": null,
        "PendingRedrive": null
      },
      "maxConcurrency": 0,
      "status": "FAILED",
      "toleratedCount": 0,
      "toleratedPercentage": 10
    }
  ],
  "percentage reached": [
    {
      "Status": "SUCCEEDED",
      "Output": "[{\"n\":1},{\"n\":2},null,{\"n\":4}]",
      "Error": "",
      "Cause": ""
    },
    {
      "items": {
        "Aborted": 0,
        "Failed": 1,
        "Pending": 0,
        "ResultsWritten": 0,
        "Running": 0,
        "Succeeded": 3,
        "TimedOut": 0,
        "Total": 4,
        "FailuresNotRedrivable": null,
        "PendingRedrive": null
      },
      "maxConcurrency": 0,
      "status": "SUCCEEDED",
      "toleratedCount": 0,
      "toleratedPercentage": 25
    }
  ]
}