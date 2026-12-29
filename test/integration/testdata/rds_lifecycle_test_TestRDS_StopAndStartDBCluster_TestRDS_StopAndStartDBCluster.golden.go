{
  "add_instance": {
    "Code": "InvalidDBClusterStateFault",
    "HTTPStatus": 400,
    "Message": "DbCluster test-stop-cluster is in stopped state but expected it to be one of available."
  },
  "delete_cluster": {
    "Code": "InvalidDBClusterStateFault",
    "HTTPStatus": 400,
    "Message": "DbCluster test-stop-cluster is in stopped state but expected it to be one of available."
  },
  "delete_instance": {
    "Code": "InvalidDBClusterStateFault",
    "HTTPStatus": 400,
    "Message": "DbCluster test-stop-cluster is in stopped state but expected it to be one of available."
  },
  "modify_cluster": {
    "Code": "InvalidDBClusterStateFault",
    "HTTPStatus": 400,
    "Message": "DbCluster test-stop-cluster is in stopped state but expected it to be one of available."
  },
  "modify_instance": {
    "Code": "InvalidDBClusterStateFault",
    "HTTPStatus": 400,
    "Message": "DbCluster test-stop-cluster is in stopped state but expected it to be one of available."
  },
  "not_aurora": {
    "Code": "InvalidDBClusterStateFault",
    "HTTPStatus": 400,
    "Message": "mysql DB clusters are not eligible for stopping and starting."
  },
  "snapshot": {
    "Code": "InvalidDBClusterStateFault",
    "HTTPStatus": 400,
    "Message": "DbCluster test-stop-cluster is in stopped state but expected it to be one of available."
  },
  "start_member": {
    "Code": "InvalidParameterCombination",
    "HTTPStatus": 400,
    "Message": "aurora-mysql DB instances are not eligible for stopping and starting."
  },
  "start_running": {
    "Code": "InvalidDBClusterStateFault",
    "HTTPStatus": 400,
    "Message": "DbCluster test-stop-cluster is in available state but expected it to be one of stopped."
  },
  "started": {
    "cluster": "available",
    "instance": "available"
  },
  "stop_again": {
    "Code": "InvalidDBClusterStateFault",
    "HTTPStatus": 400,
    "Message": "DbCluster test-stop-cluster is in stopped state but expected it to be one of available."
  },
  "stop_member": {
    "Code": "InvalidParameterCombination",
    "HTTPStatus": 400,
    "Message": "aurora-mysql DB instances are not eligible for stopping and starting."
  },
  "stopped": {
    "cluster": "stopped",
    "instance": "stopped"
  },
  "unknown": {
    "Code": "DBClusterNotFoundFault",
    "HTTPStatus": 404,
    "Message": "DB cluster not found: test-stop-unknown-cluster"
  }
}