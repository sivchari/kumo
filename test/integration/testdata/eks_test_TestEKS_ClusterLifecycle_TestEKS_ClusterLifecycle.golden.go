{
  "createAgain": {
    "Code": "ResourceInUseException",
    "Status": 409,
    "Message": "Cluster already exists with name: eks-lifecycle"
  },
  "deleteAgain": {
    "Code": "ResourceNotFoundException",
    "Status": 404,
    "Message": "No cluster found for name: eks-lifecycle"
  },
  "deleteWithNodegroup": {
    "Code": "ResourceInUseException",
    "Status": 409,
    "Message": "Cluster has nodegroups attached"
  },
  "deletedNodegroupStatus": "DELETING",
  "deletedStatus": "DELETING",
  "describeDeleted": {
    "Code": "ResourceNotFoundException",
    "Status": 404,
    "Message": "No cluster found for name: eks-lifecycle"
  },
  "listedAfter": false,
  "listedBefore": true
}