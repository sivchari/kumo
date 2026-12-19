{
  "VirtualNode": {
    "MeshName": "vn-mesh",
    "Metadata": {
      "Arn": "arn:aws:appmesh:us-east-1:000000000000:mesh/vn-mesh/virtualNode/test-vn",
      "CreatedAt": "2026-12-19T13:51:34.232Z",
      "LastUpdatedAt": "2026-12-19T13:51:34.232Z",
      "MeshOwner": "000000000000",
      "ResourceOwner": "000000000000",
      "Uid": "ede7ec86-c8c9-4fae-9295-973c56d245de",
      "Version": 1
    },
    "Spec": {
      "BackendDefaults": null,
      "Backends": null,
      "Listeners": [
        {
          "PortMapping": {
            "Port": 8080,
            "Protocol": "http"
          },
          "ConnectionPool": null,
          "HealthCheck": null,
          "OutlierDetection": null,
          "Timeout": null,
          "Tls": null
        }
      ],
      "Logging": null,
      "ServiceDiscovery": {
        "Value": {
          "Hostname": "test.local",
          "IpPreference": "",
          "ResponseType": ""
        }
      }
    },
    "Status": {
      "Status": "ACTIVE"
    },
    "VirtualNodeName": "test-vn"
  },
  "ResultMetadata": {}
}