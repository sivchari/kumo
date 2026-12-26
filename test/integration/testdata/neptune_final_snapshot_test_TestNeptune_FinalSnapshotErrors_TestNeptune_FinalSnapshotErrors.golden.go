{
  "both": {
    "Code": "InvalidParameterCombination",
    "HTTPStatus": 400,
    "Message": "FinalDBSnapshotIdentifier can not be specified when SkipFinalSnapshot is enabled."
  },
  "cluster_with_instances": {
    "Code": "InvalidDBClusterStateFault",
    "HTTPStatus": 400,
    "Message": "Cluster cannot be deleted, it still contains DB instances in non-deleting state."
  },
  "describe_both_identifiers": {
    "Code": "InvalidParameterCombination",
    "HTTPStatus": 400,
    "Message": "DBClusterIdentifier and DBClusterSnapshotIdentifier can not be specified together."
  },
  "describe_max_records": {
    "Code": "InvalidParameterValue",
    "HTTPStatus": 400,
    "Message": "Invalid value 19 for MaxRecords. Must be between 20 and 100."
  },
  "identifier_taken": {
    "Code": "DBClusterSnapshotAlreadyExistsFault",
    "HTTPStatus": 400,
    "Message": "DB cluster snapshot already exists: test-neptune-final-errors-taken"
  },
  "instance_with_identifier": {
    "Code": "InvalidParameterCombination",
    "HTTPStatus": 400,
    "Message": "FinalDBSnapshotIdentifier can not be specified when deleting a cluster instance"
  },
  "invalid_identifier": {
    "Code": "InvalidParameterValue",
    "HTTPStatus": 400,
    "Message": "Invalid value \"two--hyphens\" for FinalDBSnapshotIdentifier. It must be 1 to 255 letters, numbers or hyphens, start with a letter, and neither end with a hyphen nor contain two in a row."
  },
  "neither": {
    "Code": "InvalidParameterCombination",
    "HTTPStatus": 400,
    "Message": "FinalDBSnapshotIdentifier is required unless SkipFinalSnapshot is specified."
  },
  "snapshot_missing": {
    "Code": "DBClusterSnapshotNotFoundFault",
    "HTTPStatus": 404,
    "Message": "DB cluster snapshot not found: test-neptune-final-errors-unused"
  }
}