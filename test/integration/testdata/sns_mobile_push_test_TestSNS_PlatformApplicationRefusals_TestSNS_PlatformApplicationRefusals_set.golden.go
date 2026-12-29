{
  "empty_credential": {
    "Code": "InvalidParameter",
    "HTTPStatus": 400,
    "Message": "Invalid parameter: Attributes Reason: PlatformCredential must not be empty"
  },
  "no_attributes": {
    "Code": "InvalidParameter",
    "HTTPStatus": 400,
    "Message": "Invalid parameter: Attributes Reason: at least one attribute is required"
  },
  "not_an_application_arn": {
    "Code": "InvalidParameter",
    "HTTPStatus": 400,
    "Message": "Invalid parameter: PlatformApplicationArn Reason: arn:aws:sns:us-east-1:000000000000:a-topic is not a platform application ARN"
  },
  "sample_rate_text": {
    "Code": "InvalidParameter",
    "HTTPStatus": 400,
    "Message": "Invalid parameter: Attributes Reason: SuccessFeedbackSampleRate must be an integer between 0 and 100"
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
  }
}