{
  "empty_token": {
    "Code": "InvalidParameter",
    "HTTPStatus": 400,
    "Message": "Token is required"
  },
  "malformed_token": {
    "Code": "InvalidParameter",
    "HTTPStatus": 400,
    "Message": "Invalid parameter: Token"
  },
  "numeric_looking_token": {
    "Code": "InvalidParameter",
    "HTTPStatus": 400,
    "Message": "Invalid parameter: Token"
  },
  "token_not_an_arn": {
    "Code": "InvalidParameter",
    "HTTPStatus": 400,
    "Message": "Invalid parameter: Token"
  },
  "token_of_other_topic": {
    "Code": "InvalidParameter",
    "HTTPStatus": 400,
    "Message": "Invalid parameter: Token"
  },
  "unknown_topic": {
    "Code": "NotFound",
    "HTTPStatus": 404,
    "Message": "Topic does not exist: arn:aws:sns:us-east-1:000000000000:test-confirm-missing"
  },
  "unsubscribed_token": {
    "Code": "NotFound",
    "HTTPStatus": 404,
    "Message": "Subscription does not exist"
  }
}