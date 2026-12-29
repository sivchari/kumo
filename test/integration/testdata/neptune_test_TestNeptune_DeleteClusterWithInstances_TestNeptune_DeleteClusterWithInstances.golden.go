{
  "deleted_cluster": "deleting",
  "members": {
    "before_deleting_test-neptune-members-reader": [
      {
        "DBClusterParameterGroupStatus": "in-sync",
        "DBInstanceIdentifier": "test-neptune-members-reader",
        "IsClusterWriter": true,
        "PromotionTier": null
      }
    ],
    "before_deleting_test-neptune-members-writer": [
      {
        "DBClusterParameterGroupStatus": "in-sync",
        "DBInstanceIdentifier": "test-neptune-members-writer",
        "IsClusterWriter": true,
        "PromotionTier": null
      },
      {
        "DBClusterParameterGroupStatus": "in-sync",
        "DBInstanceIdentifier": "test-neptune-members-reader",
        "IsClusterWriter": false,
        "PromotionTier": null
      }
    ]
  },
  "refusals": {
    "before_deleting_test-neptune-members-reader": {
      "Code": "InvalidDBClusterStateFault",
      "HTTPStatus": 400,
      "Message": "Cluster cannot be deleted, it still contains DB instances in non-deleting state."
    },
    "before_deleting_test-neptune-members-writer": {
      "Code": "InvalidDBClusterStateFault",
      "HTTPStatus": 400,
      "Message": "Cluster cannot be deleted, it still contains DB instances in non-deleting state."
    }
  }
}