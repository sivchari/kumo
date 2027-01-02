{
  "cluster without a name": {
    "Code": "InvalidParameterException",
    "Status": 400,
    "Message": "Cluster name is required"
  },
  "cluster without a role": {
    "Code": "InvalidParameterException",
    "Status": 400,
    "Message": "Role ARN is required"
  },
  "node group created again": {
    "Code": "ResourceInUseException",
    "Status": 409,
    "Message": "Nodegroup already exists with name: workers"
  },
  "node group of an unknown cluster": {
    "Code": "ResourceNotFoundException",
    "Status": 404,
    "Message": "No cluster found for name: eks-unknown"
  },
  "node group without a name": {
    "Code": "InvalidParameterException",
    "Status": 400,
    "Message": "Nodegroup name is required"
  },
  "node group without a node role": {
    "Code": "InvalidParameterException",
    "Status": 400,
    "Message": "Node role is required"
  },
  "node group without subnets": {
    "Code": "InvalidParameterException",
    "Status": 400,
    "Message": "Subnets are required"
  },
  "node groups of an unknown cluster listed": {
    "Code": "ResourceNotFoundException",
    "Status": 404,
    "Message": "No cluster found for name: eks-unknown"
  },
  "unknown node group deleted": {
    "Code": "ResourceNotFoundException",
    "Status": 404,
    "Message": "No nodegroup found for name: unknown"
  },
  "unknown node group described": {
    "Code": "ResourceNotFoundException",
    "Status": 404,
    "Message": "No nodegroup found for name: unknown"
  }
}