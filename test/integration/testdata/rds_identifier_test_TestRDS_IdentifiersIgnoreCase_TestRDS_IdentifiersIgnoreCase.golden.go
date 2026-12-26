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