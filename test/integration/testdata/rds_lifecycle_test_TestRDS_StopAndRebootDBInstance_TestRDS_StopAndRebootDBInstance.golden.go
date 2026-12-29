{
  "after": "available",
  "failover": {
    "Code": "InvalidParameterCombination",
    "HTTPStatus": 400,
    "Message": "ForceFailover cannot be specified since the instance is not configured for Multi-AZ."
  },
  "invalid_name": {
    "Code": "InvalidParameterValue",
    "HTTPStatus": 400,
    "Message": "Invalid value \"two--hyphens\" for DBSnapshotIdentifier. It must be 1 to 255 letters, numbers or hyphens, start with a letter, and neither end with a hyphen nor contain two in a row."
  },
  "rebooted": "available",
  "snapshot_of": "test-stop-instance",
  "snapshot_tags": [
    {
      "Key": "env",
      "Value": "test"
    }
  ],
  "stopped": "stopped",
  "stopped_reboot": {
    "Code": "InvalidDBInstanceState",
    "HTTPStatus": 400,
    "Message": "DB instance is not in available state: test-stop-instance"
  },
  "taken_name": {
    "Code": "DBSnapshotAlreadyExists",
    "HTTPStatus": 400,
    "Message": "DB snapshot already exists: test-stop-instance-snapshot"
  },
  "unknown": {
    "Code": "DBInstanceNotFound",
    "HTTPStatus": 404,
    "Message": "DB instance not found: test-stop-unknown-instance"
  }
}