{
  "both": {
    "Code": "InvalidParameterCombination",
    "HTTPStatus": 400,
    "Message": "FinalDBSnapshotIdentifier can not be specified when SkipFinalSnapshot is enabled."
  },
  "identifier_taken": {
    "Code": "DBClusterSnapshotAlreadyExistsFault",
    "HTTPStatus": 400,
    "Message": "DB cluster snapshot already exists: test-docdb-final-errors-taken"
  },
  "invalid_identifier": {
    "Code": "InvalidParameterValue",
    "HTTPStatus": 400,
    "Message": "Invalid value \"ends-with-hyphen-\" for FinalDBSnapshotIdentifier. It must be 1 to 255 letters, numbers or hyphens, start with a letter, and neither end with a hyphen nor contain two in a row."
  },
  "neither": {
    "Code": "InvalidParameterCombination",
    "HTTPStatus": 400,
    "Message": "FinalDBSnapshotIdentifier is required unless SkipFinalSnapshot is specified."
  },
  "snapshot_missing": {
    "Code": "DBClusterSnapshotNotFoundFault",
    "HTTPStatus": 404,
    "Message": "DB cluster snapshot not found: test-docdb-final-errors-unused"
  }
}