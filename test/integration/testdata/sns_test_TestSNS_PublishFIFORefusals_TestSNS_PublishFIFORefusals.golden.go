{
  "content_topic_no_group": {
    "Code": "InvalidParameter",
    "HTTPStatus": 400,
    "Message": "Invalid parameter: The MessageGroupId parameter is required for FIFO topics"
  },
  "dedup_id_not_printable": {
    "Code": "InvalidParameter",
    "HTTPStatus": 400,
    "Message": "Invalid parameter: The MessageDeduplicationId parameter can only include alphanumeric and punctuation characters. 1 to 128 in length"
  },
  "dedup_id_too_long": {
    "Code": "InvalidParameter",
    "HTTPStatus": 400,
    "Message": "Invalid parameter: The MessageDeduplicationId parameter can only include alphanumeric and punctuation characters. 1 to 128 in length"
  },
  "group_id_too_long": {
    "Code": "InvalidParameter",
    "HTTPStatus": 400,
    "Message": "Invalid parameter: The MessageGroupId parameter can only include alphanumeric and punctuation characters. 1 to 128 in length"
  },
  "missing_dedup_id": {
    "Code": "InvalidParameter",
    "HTTPStatus": 400,
    "Message": "Invalid parameter: The topic should either have ContentBasedDeduplication enabled or MessageDeduplicationId provided explicitly"
  },
  "missing_group_id": {
    "Code": "InvalidParameter",
    "HTTPStatus": 400,
    "Message": "Invalid parameter: The MessageGroupId parameter is required for FIFO topics"
  }
}