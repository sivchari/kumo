{
  "dedup_id_malformed": {
    "Code": "InvalidParameter",
    "HTTPStatus": 400,
    "Message": "Invalid parameter: The MessageDeduplicationId parameter can only include alphanumeric and punctuation characters. 1 to 128 in length"
  },
  "dedup_id_on_standard": {
    "Code": "InvalidParameter",
    "HTTPStatus": 400,
    "Message": "Invalid parameter: MessageDeduplicationId Reason: The request includes MessageDeduplicationId parameter that is not valid for this topic type"
  },
  "empty_message": {
    "Code": "InvalidParameter",
    "HTTPStatus": 400,
    "Message": "Invalid parameter: Empty message"
  },
  "empty_type": {
    "Code": "ParameterValueInvalid",
    "HTTPStatus": 400,
    "Message": "The message attribute 'untyped' must contain non-empty message attribute type."
  },
  "group_id_malformed": {
    "Code": "InvalidParameter",
    "HTTPStatus": 400,
    "Message": "Invalid parameter: The MessageGroupId parameter can only include alphanumeric and punctuation characters. 1 to 128 in length"
  },
  "message_too_long": {
    "Code": "InvalidParameter",
    "HTTPStatus": 400,
    "Message": "Invalid parameter: Message too long"
  },
  "number_not_number": {
    "Code": "ParameterValueInvalid",
    "HTTPStatus": 400,
    "Message": "Could not cast message attribute 'broken' value to number."
  },
  "reserved_amazon": {
    "Code": "ParameterValueInvalid",
    "HTTPStatus": 400,
    "Message": "Message attribute names starting with 'AWS.' or 'Amazon.' are reserved for use by Amazon."
  },
  "reserved_attribute": {
    "Code": "ParameterValueInvalid",
    "HTTPStatus": 400,
    "Message": "Message attribute names starting with 'AWS.' or 'Amazon.' are reserved for use by Amazon."
  },
  "structure_no_default": {
    "Code": "InvalidParameter",
    "HTTPStatus": 400,
    "Message": "Invalid parameter: Message Structure - No default entry in JSON message body"
  },
  "subject_too_long": {
    "Code": "InvalidParameter",
    "HTTPStatus": 400,
    "Message": "Invalid parameter: Subject"
  },
  "topic_size_limit": {
    "Code": "InvalidParameter",
    "HTTPStatus": 400,
    "Message": "Invalid parameter: Message too long"
  },
  "topic_size_limit_with_attribute": {
    "Code": "InvalidParameter",
    "HTTPStatus": 400,
    "Message": "Invalid parameter: Message too long"
  },
  "unknown_topic": {
    "Code": "NotFound",
    "HTTPStatus": 404,
    "Message": "Topic does not exist: arn:aws:sns:us-east-1:000000000000:test-publish-refusals-missing"
  },
  "unknown_type": {
    "Code": "ParameterValueInvalid",
    "HTTPStatus": 400,
    "Message": "The message attribute 'category' has an invalid message attribute type, the set of supported type prefixes is Binary, Number, and String."
  }
}