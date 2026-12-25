{
  "cluster_both": {
    "Code": "InvalidParameterCombination",
    "HTTPStatus": 400,
    "Message": "FinalDBSnapshotIdentifier can not be specified when SkipFinalSnapshot is enabled."
  },
  "cluster_identifier_taken": {
    "Code": "DBClusterSnapshotAlreadyExistsFault",
    "HTTPStatus": 400,
    "Message": "DB cluster snapshot already exists: test-final-errors-taken-cluster"
  },
  "cluster_invalid_identifier": {
    "Code": "InvalidParameterValue",
    "HTTPStatus": 400,
    "Message": "Invalid value \"two--hyphens\" for FinalDBSnapshotIdentifier. It must be 1 to 255 letters, numbers or hyphens, start with a letter, and neither end with a hyphen nor contain two in a row."
  },
  "cluster_neither": {
    "Code": "InvalidParameterCombination",
    "HTTPStatus": 400,
    "Message": "FinalDBSnapshotIdentifier is required unless SkipFinalSnapshot is specified."
  },
  "cluster_snapshot_missing": {
    "Code": "DBClusterSnapshotNotFoundFault",
    "HTTPStatus": 404,
    "Message": "DB cluster snapshot not found: test-final-errors-unused"
  },
  "cluster_with_instances_neither": {
    "Code": "InvalidParameterCombination",
    "HTTPStatus": 400,
    "Message": "FinalDBSnapshotIdentifier is required unless SkipFinalSnapshot is specified."
  },
  "instance_both": {
    "Code": "InvalidParameterCombination",
    "HTTPStatus": 400,
    "Message": "FinalDBSnapshotIdentifier can not be specified when SkipFinalSnapshot is enabled."
  },
  "instance_identifier_taken": {
    "Code": "DBSnapshotAlreadyExists",
    "HTTPStatus": 400,
    "Message": "DB snapshot already exists: test-final-errors-taken"
  },
  "instance_invalid_identifier": {
    "Code": "InvalidParameterValue",
    "HTTPStatus": 400,
    "Message": "Invalid value \"ends-with-hyphen-\" for FinalDBSnapshotIdentifier. It must be 1 to 255 letters, numbers or hyphens, start with a letter, and neither end with a hyphen nor contain two in a row."
  },
  "instance_neither": {
    "Code": "InvalidParameterCombination",
    "HTTPStatus": 400,
    "Message": "FinalDBSnapshotIdentifier is required unless SkipFinalSnapshot is specified."
  },
  "snapshot_missing": {
    "Code": "DBSnapshotNotFound",
    "HTTPStatus": 404,
    "Message": "DB snapshot not found: test-final-errors-unused"
  }
}