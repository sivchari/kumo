{
  "outcomes": {
    "allTooNew": {
      "Outcome": "ok",
      "Rejected": {
        "ExpiredLogEventEndIndex": null,
        "TooNewLogEventStartIndex": 0,
        "TooOldLogEventEndIndex": null
      }
    },
    "emptyMessage": {
      "Outcome": "InvalidParameterException: 1 validation error detected: Value at 'logEvents.1.member.message' failed to satisfy constraint: Member must have length greater than or equal to 1",
      "Rejected": null
    },
    "expired": {
      "Outcome": "ok",
      "Rejected": {
        "ExpiredLogEventEndIndex": 2,
        "TooNewLogEventStartIndex": null,
        "TooOldLogEventEndIndex": 1
      }
    },
    "moreThanADay": {
      "Outcome": "InvalidParameterException: The batch of log events in a single PutLogEvents request cannot span more than 24 hours.",
      "Rejected": null
    },
    "noEvents": {
      "Outcome": "InvalidParameterException: 1 validation error detected: Value at 'logEvents' failed to satisfy constraint: Member must not be empty",
      "Rejected": null
    },
    "outOfOrder": {
      "Outcome": "InvalidParameterException: Log events in a single PutLogEvents request must be in chronological order.",
      "Rejected": null
    },
    "rejected": {
      "Outcome": "ok",
      "Rejected": {
        "ExpiredLogEventEndIndex": null,
        "TooNewLogEventStartIndex": 2,
        "TooOldLogEventEndIndex": 1
      }
    },
    "tooManyBytes": {
      "Outcome": "InvalidParameterException: Upload batch too large: 1048602 bytes exceeds limit of 1048576",
      "Rejected": null
    },
    "tooManyEvents": {
      "Outcome": "InvalidParameterException: 1 validation error detected: Value at 'logEvents' failed to satisfy constraint: Member must have length less than or equal to 10000",
      "Rejected": null
    }
  },
  "stored": [
    "kept",
    "within retention"
  ]
}