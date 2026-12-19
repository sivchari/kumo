{
  "batch_too_long": {
    "Code": "BatchRequestTooLong",
    "HTTPStatus": 400,
    "Message": "The length of all the batched messages put together is more than the limit."
  },
  "duplicate_entry_id": {
    "Code": "BatchEntryIdsNotDistinct",
    "HTTPStatus": 400,
    "Message": "Two or more batch entries in the request have the same Id."
  },
  "empty_batch": {
    "Code": "EmptyBatchRequest",
    "HTTPStatus": 400,
    "Message": "The batch request doesn't contain any entries."
  },
  "entry_id_too_long": {
    "Code": "InvalidBatchEntryId",
    "HTTPStatus": 400,
    "Message": "The Id of a batch entry in a batch request doesn't abide by the specification."
  },
  "invalid_entry_id": {
    "Code": "InvalidBatchEntryId",
    "HTTPStatus": 400,
    "Message": "The Id of a batch entry in a batch request doesn't abide by the specification."
  },
  "number_not_number": {
    "Code": "ParameterValueInvalid",
    "HTTPStatus": 400,
    "Message": "Could not cast message attribute 'broken' value to number."
  },
  "reserved_attribute": {
    "Code": "ParameterValueInvalid",
    "HTTPStatus": 400,
    "Message": "Message attribute names starting with 'AWS.' or 'Amazon.' are reserved for use by Amazon."
  },
  "too_many_entries": {
    "Code": "TooManyEntriesInBatchRequest",
    "HTTPStatus": 400,
    "Message": "The batch request contains more entries than permissible."
  },
  "unknown_topic": {
    "Code": "NotFound",
    "HTTPStatus": 404,
    "Message": "Topic does not exist: arn:aws:sns:us-east-1:000000000000:test-publish-batch-missing"
  },
  "unknown_type": {
    "Code": "ParameterValueInvalid",
    "HTTPStatus": 400,
    "Message": "The message attribute 'category' has an invalid message attribute type, the set of supported type prefixes is Binary, Number, and String."
  }
}