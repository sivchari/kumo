{
  "Route": {
    "MeshName": "route-mesh",
    "Metadata": {
      "Arn": "arn:aws:appmesh:us-east-1:000000000000:mesh/route-mesh/virtualRouter/route-vr/route/test-route",
      "CreatedAt": "2026-12-19T13:51:34.245Z",
      "LastUpdatedAt": "2026-12-19T13:51:34.245Z",
      "MeshOwner": "000000000000",
      "ResourceOwner": "000000000000",
      "Uid": "60c94c3d-4a21-4f89-ad5a-a0257a3fc805",
      "Version": 1
    },
    "RouteName": "test-route",
    "Spec": {
      "GrpcRoute": null,
      "Http2Route": null,
      "HttpRoute": {
        "Action": {
          "WeightedTargets": [
            {
              "VirtualNode": "route-vn",
              "Weight": 100,
              "Port": null
            }
          ]
        },
        "Match": {
          "Headers": null,
          "Method": "",
          "Path": null,
          "Port": null,
          "Prefix": "/",
          "QueryParameters": null,
          "Scheme": ""
        },
        "RetryPolicy": null,
        "Timeout": null
      },
      "Priority": null,
      "TcpRoute": null
    },
    "Status": {
      "Status": "ACTIVE"
    },
    "VirtualRouterName": "route-vr"
  },
  "ResultMetadata": {}
}