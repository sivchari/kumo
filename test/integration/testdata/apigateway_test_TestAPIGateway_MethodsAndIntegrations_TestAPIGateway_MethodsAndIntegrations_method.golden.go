{
  "ApiKeyRequired": true,
  "AuthorizationScopes": null,
  "AuthorizationType": "AWS_IAM",
  "AuthorizerId": null,
  "HttpMethod": "GET",
  "MethodIntegration": {
    "CacheKeyParameters": [
      "method.request.header.A"
    ],
    "CacheNamespace": "namespace",
    "ConnectionId": "link",
    "ConnectionType": "VPC_LINK",
    "ContentHandling": "CONVERT_TO_TEXT",
    "Credentials": null,
    "HttpMethod": "POST",
    "IntegrationResponses": null,
    "IntegrationTarget": null,
    "PassthroughBehavior": "NEVER",
    "RequestParameters": {
      "integration.request.header.A": "method.request.header.A"
    },
    "RequestTemplates": {
      "application/json": "{}"
    },
    "ResponseTransferMode": "",
    "TimeoutInMillis": 1000,
    "TlsConfig": null,
    "Type": "HTTP_PROXY",
    "Uri": "http://localhost:9/backend"
  },
  "MethodResponses": null,
  "OperationName": "list",
  "RequestModels": null,
  "RequestParameters": null,
  "RequestValidatorId": null,
  "ResultMetadata": {}
}