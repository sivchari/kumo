{
  "1 created": {
    "configuration": {
      "ExecuteCommandConfiguration": {
        "KmsKeyId": null,
        "LogConfiguration": null,
        "Logging": "DEFAULT"
      },
      "ManagedStorageConfiguration": null
    },
    "connect": null,
    "providers": [],
    "settings": [
      {
        "Name": "containerInsights",
        "Value": "disabled"
      }
    ],
    "strategy": []
  },
  "2 nothing included": {
    "configuration": null,
    "connect": null,
    "providers": [],
    "settings": null,
    "strategy": []
  },
  "3 updated": {
    "configuration": {
      "ExecuteCommandConfiguration": {
        "KmsKeyId": null,
        "LogConfiguration": null,
        "Logging": "DEFAULT"
      },
      "ManagedStorageConfiguration": null
    },
    "connect": {
      "Namespace": "arn:aws:servicediscovery:us-east-1:000000000000:namespace/ns-one"
    },
    "providers": [],
    "settings": [
      {
        "Name": "containerInsights",
        "Value": "enhanced"
      }
    ],
    "strategy": []
  },
  "4 with capacity providers": {
    "configuration": null,
    "connect": {
      "Namespace": "arn:aws:servicediscovery:us-east-1:000000000000:namespace/ns-one"
    },
    "providers": [
      "FARGATE",
      "FARGATE_SPOT"
    ],
    "settings": null,
    "strategy": [
      {
        "CapacityProvider": "FARGATE_SPOT",
        "Base": 0,
        "Weight": 1
      }
    ]
  },
  "5 unknown provider": "InvalidParameterException",
  "6 strategy of another provider": "InvalidParameterException",
  "7 without capacity providers": {
    "configuration": null,
    "connect": {
      "Namespace": "arn:aws:servicediscovery:us-east-1:000000000000:namespace/ns-one"
    },
    "providers": [],
    "settings": null,
    "strategy": []
  },
  "8 bad setting": "InvalidParameterException",
  "9 unknown cluster": "ClusterNotFoundException"
}