{
  "deleted_cluster": "deleting",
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