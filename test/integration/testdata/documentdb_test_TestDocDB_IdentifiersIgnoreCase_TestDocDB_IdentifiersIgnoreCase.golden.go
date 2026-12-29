{
  "cluster": "test-docdb-case-cluster",
  "described": "test-docdb-case-instance",
  "duplicate": {
    "Code": "DBClusterAlreadyExistsFault",
    "HTTPStatus": 400,
    "Message": "DB cluster already exists: test-docdb-case-cluster"
  },
  "instance": "test-docdb-case-instance",
  "instance_cluster": "test-docdb-case-cluster",
  "invalid_cluster": {
    "Code": "InvalidParameterValue",
    "HTTPStatus": 400,
    "Message": "Invalid value \"ends-with-\" for DBClusterIdentifier. It must be 1 to 63 letters, numbers or hyphens, start with a letter, and neither end with a hyphen nor contain two in a row."
  },
  "invalid_instance": {
    "Code": "InvalidParameterValue",
    "HTTPStatus": 400,
    "Message": "Invalid value \"two--hyphens\" for DBInstanceIdentifier. It must be 1 to 63 letters, numbers or hyphens, start with a letter, and neither end with a hyphen nor contain two in a row."
  },
  "tags": 0
}