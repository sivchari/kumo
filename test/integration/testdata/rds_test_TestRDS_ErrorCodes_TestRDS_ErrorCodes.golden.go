{
  "cluster_duplicate": {
    "Code": "DBClusterAlreadyExistsFault",
    "HTTPStatus": 400,
    "Message": "DB cluster already exists: test-error-codes-cluster"
  },
  "cluster_missing": {
    "Code": "DBClusterNotFoundFault",
    "HTTPStatus": 404,
    "Message": "DB cluster not found: test-error-codes-missing-cluster"
  },
  "instance_duplicate": {
    "Code": "DBInstanceAlreadyExists",
    "HTTPStatus": 400,
    "Message": "DB instance already exists: test-error-codes-instance"
  },
  "instance_missing": {
    "Code": "DBInstanceNotFound",
    "HTTPStatus": 404,
    "Message": "DB instance not found: test-error-codes-instance"
  },
  "instance_not_stopped": {
    "Code": "InvalidDBInstanceState",
    "HTTPStatus": 400,
    "Message": "DB instance is not in stopped state: test-error-codes-instance"
  },
  "snapshot_duplicate": {
    "Code": "DBSnapshotAlreadyExists",
    "HTTPStatus": 400,
    "Message": "DB snapshot already exists: test-error-codes-snapshot"
  },
  "snapshot_missing": {
    "Code": "DBSnapshotNotFound",
    "HTTPStatus": 404,
    "Message": "DB snapshot not found: test-error-codes-missing-snapshot"
  }
}