{
  "redrive_policy_not_json": {
    "Code": "InvalidParameter",
    "HTTPStatus": 400,
    "Message": "Invalid parameter: RedrivePolicy: it must be a JSON object"
  },
  "unknown_protocol": {
    "Code": "InvalidParameter",
    "HTTPStatus": 400,
    "Message": "Invalid parameter: Protocol carrier-pigeon is not supported"
  },
  "unknown_topic": {
    "Code": "NotFound",
    "HTTPStatus": 404,
    "Message": "Topic does not exist: arn:aws:sns:us-east-1:000000000000:test-subscribe-refusals-missing"
  }
}