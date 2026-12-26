{
  "leading_digit": {
    "Code": "InvalidParameterValue",
    "HTTPStatus": 400,
    "Message": "Invalid value \"1-snapshot\" for DBSnapshotIdentifier. It must be 1 to 255 letters, numbers or hyphens, start with a letter, and neither end with a hyphen nor contain two in a row."
  },
  "no_instance": {
    "Code": "DBInstanceNotFound",
    "HTTPStatus": 404,
    "Message": "DB instance not found: test-snapshot-errors-absent"
  },
  "taken": {
    "Code": "DBSnapshotAlreadyExists",
    "HTTPStatus": 400,
    "Message": "DB snapshot already exists: test-snapshot-errors-taken"
  },
  "trailing_hyphen": {
    "Code": "InvalidParameterValue",
    "HTTPStatus": 400,
    "Message": "Invalid value \"snapshot-\" for DBSnapshotIdentifier. It must be 1 to 255 letters, numbers or hyphens, start with a letter, and neither end with a hyphen nor contain two in a row."
  },
  "underscore": {
    "Code": "InvalidParameterValue",
    "HTTPStatus": 400,
    "Message": "Invalid value \"snap_shot\" for DBSnapshotIdentifier. It must be 1 to 255 letters, numbers or hyphens, start with a letter, and neither end with a hyphen nor contain two in a row."
  }
}