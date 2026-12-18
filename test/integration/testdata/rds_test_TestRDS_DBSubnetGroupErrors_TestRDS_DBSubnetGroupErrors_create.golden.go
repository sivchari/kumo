{
  "duplicate": {
    "Code": "DBSubnetGroupAlreadyExists",
    "HTTPStatus": 400,
    "Message": "The DB subnet group 'test-subnet-group-errors' already exists."
  },
  "reserved_name": {
    "Code": "InvalidParameterValue",
    "HTTPStatus": 400,
    "Message": "The DB subnet group name 'default' is reserved."
  },
  "single_az": {
    "Code": "DBSubnetGroupDoesNotCoverEnoughAZs",
    "HTTPStatus": 400,
    "Message": "The DB subnet group doesn't meet Availability Zone (AZ) coverage requirement. Current AZ coverage: us-east-1a. Add subnets to cover at least 2 AZs."
  },
  "unknown_subnet": {
    "Code": "InvalidParameterValue",
    "HTTPStatus": 400,
    "Message": "The subnet ID 'subnet-doesnotexist' does not exist"
  }
}