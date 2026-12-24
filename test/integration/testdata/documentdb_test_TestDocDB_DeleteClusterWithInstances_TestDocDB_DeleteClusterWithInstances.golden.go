{
  "deleted_cluster": "deleting",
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