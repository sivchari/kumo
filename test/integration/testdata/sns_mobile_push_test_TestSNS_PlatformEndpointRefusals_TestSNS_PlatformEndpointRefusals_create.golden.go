{
  "enabled_not_boolean": {
    "Code": "InvalidParameter",
    "HTTPStatus": 400,
    "Message": "Invalid parameter: Attributes Reason: Invalid value for attribute: Enabled"
  },
  "not_an_application": {
    "Code": "InvalidParameter",
    "HTTPStatus": 400,
    "Message": "Invalid parameter: PlatformApplicationArn Reason: arn:aws:sns:us-east-1:000000000000:a-topic is not a platform application ARN"
  },
  "unknown_application": {
    "Code": "NotFound",
    "HTTPStatus": 404,
    "Message": "PlatformApplication does not exist"
  },
  "unknown_attribute": {
    "Code": "InvalidParameter",
    "HTTPStatus": 400,
    "Message": "Invalid parameter: Attributes Reason: Invalid attribute name: Colour"
  },
  "user_data_over_2kb": {
    "Code": "InvalidParameter",
    "HTTPStatus": 400,
    "Message": "Invalid parameter: Attributes Reason: CustomUserData must be less than 2KB"
  }
}