{
  "cluster": "test-neptune-case-cluster",
  "cluster_group": "test-neptune-case-group",
  "described": "test-neptune-case-instance",
  "duplicate": {
    "Code": "DBClusterAlreadyExistsFault",
    "HTTPStatus": 400,
    "Message": "DB cluster already exists: test-neptune-case-cluster"
  },
  "instance": "test-neptune-case-instance",
  "instance_cluster": "test-neptune-case-cluster",
  "instance_group": {
    "DBSubnetGroupArn": null,
    "DBSubnetGroupDescription": null,
    "DBSubnetGroupName": "test-neptune-case-group",
    "SubnetGroupStatus": null,
    "Subnets": null,
    "VpcId": null
  },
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