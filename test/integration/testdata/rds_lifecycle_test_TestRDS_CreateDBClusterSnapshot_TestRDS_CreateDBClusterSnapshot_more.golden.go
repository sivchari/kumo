{
  "described": 2,
  "invalid": {
    "Code": "InvalidParameterValue",
    "HTTPStatus": 400,
    "Message": "Invalid value \"two--hyphens\" for DBClusterSnapshotIdentifier. It must be 1 to 255 letters, numbers or hyphens, start with a letter, and neither end with a hyphen nor contain two in a row."
  },
  "tags": [
    {
      "Key": "kind",
      "Value": "manual"
    }
  ],
  "taken": {
    "Code": "DBClusterSnapshotAlreadyExistsFault",
    "HTTPStatus": 400,
    "Message": "DB cluster snapshot already exists: test-manual-snapshot"
  },
  "unknown": {
    "Code": "DBClusterNotFoundFault",
    "HTTPStatus": 404,
    "Message": "DB cluster not found: test-manual-snapshot-unknown"
  }
}