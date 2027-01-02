{
  "add_to_missing_provider": {
    "Code": "NoSuchEntity",
    "HTTPStatus": 404,
    "Message": "OpenID Connect provider arn:aws:iam::000000000000:oidc-provider/iam-missing does not exist."
  },
  "client_id_over_quota": {
    "Code": "LimitExceeded",
    "HTTPStatus": 409,
    "Message": "Cannot exceed quota for ClientIdsPerOpenIdConnectProvider: 100"
  },
  "long_client_id": {
    "Code": "ValidationError",
    "HTTPStatus": 400,
    "Message": "1 validation error detected: Value 'aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa' at 'clientID' failed to satisfy constraint: Member must have length less than or equal to 255"
  },
  "remove_from_missing_provider": {
    "Code": "NoSuchEntity",
    "HTTPStatus": 404,
    "Message": "OpenID Connect provider arn:aws:iam::000000000000:oidc-provider/iam-missing does not exist."
  }
}