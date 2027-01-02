{
  "names": [
    "a",
    "b",
    "c"
  ],
  "refusals": {
    "maxResults 0": {
      "Code": "InvalidParameterException",
      "Status": 400,
      "Message": "maxResults must be between 1 and 100"
    },
    "maxResults 101": {
      "Code": "InvalidParameterException",
      "Status": 400,
      "Message": "maxResults must be between 1 and 100"
    },
    "unknown token": {
      "Code": "InvalidParameterException",
      "Status": 400,
      "Message": "Invalid nextToken"
    }
  }
}