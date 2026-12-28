{
  "errors": {
    "diagnostics": [
      "ERROR MISSING_TRANSITION_TARGET /States/A/Next",
      "ERROR INVALID_RESOURCE /States/B/Resource"
    ],
    "result": "FAIL",
    "truncated": false
  },
  "first error only": {
    "diagnostics": [
      "ERROR MISSING_TRANSITION_TARGET /States/A/Next"
    ],
    "result": "FAIL",
    "truncated": true
  },
  "warnings asked for": {
    "diagnostics": [
      "WARNING UNREACHABLE_STATE /States/B"
    ],
    "result": "OK",
    "truncated": false
  },
  "warnings by default": {
    "diagnostics": [],
    "result": "OK",
    "truncated": false
  }
}