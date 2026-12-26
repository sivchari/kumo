{
  "describe_missing": {
    "Code": "DBSnapshotNotFound",
    "HTTPStatus": 404,
    "Message": "DB snapshot not found: test-attribute-errors-absent"
  },
  "encrypted_public": {
    "Code": "InvalidParameterValue",
    "HTTPStatus": 400,
    "Message": "Encrypted DB snapshots can not be shared publicly."
  },
  "modify_missing": {
    "Code": "DBSnapshotNotFound",
    "HTTPStatus": 404,
    "Message": "DB snapshot not found: test-attribute-errors-absent"
  },
  "not_an_account": {
    "Code": "InvalidParameterValue",
    "HTTPStatus": 400,
    "Message": "Invalid value \"everyone\". It must be an AWS account ID or all."
  },
  "too_many_accounts": {
    "Code": "SharedSnapshotQuotaExceeded",
    "HTTPStatus": 400,
    "Message": "A DB snapshot can not be shared with more than 20 accounts."
  },
  "unknown_attribute": {
    "Code": "InvalidParameterValue",
    "HTTPStatus": 400,
    "Message": "Invalid attribute name \"copy\". The only attribute of a DB snapshot is restore."
  }
}