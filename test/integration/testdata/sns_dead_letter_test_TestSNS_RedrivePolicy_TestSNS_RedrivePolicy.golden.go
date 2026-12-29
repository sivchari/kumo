{
  "a_topic": {
    "Code": "InvalidParameter",
    "HTTPStatus": 400,
    "Message": "Invalid parameter: RedrivePolicy: deadLetterTargetArn must be the ARN of an SQS queue"
  },
  "another_account": {
    "Code": "InvalidParameter",
    "HTTPStatus": 400,
    "Message": "Invalid parameter: RedrivePolicy: the queue must be in the account and region of the subscription"
  },
  "another_region": {
    "Code": "InvalidParameter",
    "HTTPStatus": 400,
    "Message": "Invalid parameter: RedrivePolicy: the queue must be in the account and region of the subscription"
  },
  "fifo_for_standard": {
    "Code": "InvalidParameter",
    "HTTPStatus": 400,
    "Message": "Invalid parameter: RedrivePolicy: the queue of a FIFO topic must be a FIFO queue, that of a standard topic a standard queue"
  },
  "no_target": {
    "Code": "InvalidParameter",
    "HTTPStatus": 400,
    "Message": "Invalid parameter: RedrivePolicy: deadLetterTargetArn must be the ARN of an SQS queue"
  },
  "not_json": {
    "Code": "InvalidParameter",
    "HTTPStatus": 400,
    "Message": "Invalid parameter: RedrivePolicy: it must be a JSON object"
  }
}