{
  "deleted_cluster": "deleting",
  "members": {
    "before_deleting_test-docdb-members-reader": [
      {
        "DBClusterParameterGroupStatus": "in-sync",
        "DBInstanceIdentifier": "test-docdb-members-reader",
        "IsClusterWriter": true,
        "PromotionTier": null
      }
    ],
    "before_deleting_test-docdb-members-writer": [
      {
        "DBClusterParameterGroupStatus": "in-sync",
        "DBInstanceIdentifier": "test-docdb-members-writer",
        "IsClusterWriter": true,
        "PromotionTier": null
      },
      {
        "DBClusterParameterGroupStatus": "in-sync",
        "DBInstanceIdentifier": "test-docdb-members-reader",
        "IsClusterWriter": false,
        "PromotionTier": null
      }
    ]
  },
  "refusals": {
    "before_deleting_test-docdb-members-reader": {
      "Code": "InvalidDBClusterStateFault",
      "HTTPStatus": 400,
      "Message": "Cluster cannot be deleted, it still contains DB instances in non-deleting state."
    },
    "before_deleting_test-docdb-members-writer": {
      "Code": "InvalidDBClusterStateFault",
      "HTTPStatus": 400,
      "Message": "Cluster cannot be deleted, it still contains DB instances in non-deleting state."
    }
  }
}