{
  "cluster_in_use": {
    "Code": "InvalidDBClusterStateFault",
    "HTTPStatus": 400,
    "Message": "Cluster cannot be deleted, it still contains DB instances in non-deleting state."
  },
  "missing_cluster": {
    "Code": "DBClusterNotFoundFault",
    "HTTPStatus": 404,
    "Message": "DB cluster not found: test-aurora-members-missing"
  },
  "promotion_tier": {
    "Code": "InvalidParameterValue",
    "HTTPStatus": 400,
    "Message": "Invalid value 16 for PromotionTier. Must be between 0 and 15."
  }
}