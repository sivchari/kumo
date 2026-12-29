{
  "create_duplicate": {
    "Code": "EntityAlreadyExists",
    "HTTPStatus": 409,
    "Message": "OpenID Connect provider arn:aws:iam::000000000000:oidc-provider/token.actions.githubusercontent.com already exists."
  },
  "create_short_thumbprint": {
    "Code": "ValidationError",
    "HTTPStatus": 400,
    "Message": "1 validation error detected: Value '6938fd4d98bab03faadb97b34396831e3780aea' at 'thumbprintList.1.member' failed to satisfy constraint: Member must have length equal to 40"
  },
  "create_without_https": {
    "Code": "InvalidInput",
    "HTTPStatus": 400,
    "Message": "Invalid Open ID Connect Provider URL"
  },
  "delete_deleted": {
    "Code": "NoSuchEntity",
    "HTTPStatus": 404,
    "Message": "OpenID Connect provider arn:aws:iam::000000000000:oidc-provider/token.actions.githubusercontent.com does not exist."
  },
  "get_deleted": {
    "Code": "NoSuchEntity",
    "HTTPStatus": 404,
    "Message": "OpenID Connect provider arn:aws:iam::000000000000:oidc-provider/token.actions.githubusercontent.com does not exist."
  },
  "update_short_thumbprint": {
    "Code": "ValidationError",
    "HTTPStatus": 400,
    "Message": "1 validation error detected: Value '6938fd4d98bab03faadb97b34396831e3780aea' at 'thumbprintList.1.member' failed to satisfy constraint: Member must have length equal to 40"
  }
}