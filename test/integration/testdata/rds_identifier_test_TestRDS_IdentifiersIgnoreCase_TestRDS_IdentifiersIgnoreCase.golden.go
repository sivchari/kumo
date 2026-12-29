{
  "cluster_member": "test-case-instance",
  "cluster_snapshot": "test-case-final-cluster",
  "deleted_cluster": "test-case-cluster",
  "duplicate_cluster": {
    "Code": "DBClusterAlreadyExistsFault",
    "HTTPStatus": 400,
    "Message": "DB cluster already exists: test-case-cluster"
  },
  "duplicate_instance": {
    "Code": "DBInstanceAlreadyExists",
    "HTTPStatus": 400,
    "Message": "DB instance already exists: test-case-instance"
  },
  "instance": "test-case-instance",
  "instance_cluster": "test-case-cluster",
  "invalid_cluster": {
    "Code": "InvalidParameterValue",
    "HTTPStatus": 400,
    "Message": "Invalid value \"1-starts-with-a-digit\" for DBClusterIdentifier. It must be 1 to 63 letters, numbers or hyphens, start with a letter, and neither end with a hyphen nor contain two in a row."
  },
  "invalid_instance": {
    "Code": "InvalidParameterValue",
    "HTTPStatus": 400,
    "Message": "Invalid value \"two--hyphens\" for DBInstanceIdentifier. It must be 1 to 63 letters, numbers or hyphens, start with a letter, and neither end with a hyphen nor contain two in a row."
  },
  "snapshot": "test-case-snapshot",
  "snapshot_of": "test-case-instance",
  "snapshots_found": 1,
  "snapshots_of_cluster": 1,
  "tags": [
    {
      "Key": "env",
      "Value": "test"
    }
  ]
}