{
  "set_empty_array": {
    "Code": "InvalidParameter",
    "HTTPStatus": 400,
    "Message": "Invalid parameter: FilterPolicy: empty arrays are not allowed"
  },
  "set_scope_of_nested_policy": {
    "Code": "InvalidParameter",
    "HTTPStatus": 400,
    "Message": "Invalid parameter: Filter policy scope MessageAttributes does not support nested filter policy"
  },
  "subscribe_nested": {
    "Code": "InvalidParameter",
    "HTTPStatus": 400,
    "Message": "Invalid parameter: Filter policy scope MessageAttributes does not support nested filter policy"
  },
  "subscribe_not_json": {
    "Code": "InvalidParameter",
    "HTTPStatus": 400,
    "Message": "Invalid parameter: Attributes Reason: FilterPolicy: the pattern must be a single JSON object"
  },
  "subscribe_six_keys": {
    "Code": "InvalidParameter",
    "HTTPStatus": 400,
    "Message": "Invalid parameter: Attributes Reason: FilterPolicy: a filter policy can not have more than 5 keys"
  },
  "subscribe_too_complex": {
    "Code": "InvalidParameter",
    "HTTPStatus": 400,
    "Message": "Invalid parameter: Attributes Reason: FilterPolicy: the filter policy is too complex"
  },
  "subscribe_unknown_operator": {
    "Code": "InvalidParameter",
    "HTTPStatus": 400,
    "Message": "Invalid parameter: Attributes Reason: FilterPolicy: unrecognized match type starts-with"
  },
  "subscribe_unknown_scope": {
    "Code": "InvalidParameter",
    "HTTPStatus": 400,
    "Message": "Invalid parameter: FilterPolicyScope: Invalid value [MessageHeaders]. Please use either MessageBody or MessageAttributes"
  }
}