{
  "duplicate_keys": {
    "Code": "InvalidInput",
    "HTTPStatus": 400,
    "Message": "Duplicate tag keys found. Please note that Tag keys are case insensitive."
  },
  "fifty_first_tag": {
    "Code": "LimitExceeded",
    "HTTPStatus": 409,
    "Message": "Cannot exceed quota for UserTags: 50"
  },
  "forbidden_key": {
    "Code": "ValidationError",
    "HTTPStatus": 400,
    "Message": "1 validation error detected: Value 'bad#key' at 'tags.1.member.key' failed to satisfy constraint: Member must satisfy regular expression pattern: [\\p{L}\\p{Z}\\p{N}_.:/=+\\-@]+"
  },
  "forbidden_value": {
    "Code": "ValidationError",
    "HTTPStatus": 400,
    "Message": "1 validation error detected: Value 'bad#value' at 'tags.1.member.value' failed to satisfy constraint: Member must satisfy regular expression pattern: [\\p{L}\\p{Z}\\p{N}_.:/=+\\-@]*"
  },
  "list_of_missing_role": {
    "Code": "NoSuchEntity",
    "HTTPStatus": 404,
    "Message": "The role with name iam-missing cannot be found."
  },
  "list_of_missing_user": {
    "Code": "NoSuchEntity",
    "HTTPStatus": 404,
    "Message": "The user with name iam-missing cannot be found."
  },
  "long_key": {
    "Code": "ValidationError",
    "HTTPStatus": 400,
    "Message": "1 validation error detected: Value 'kkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkk' at 'tags.1.member.key' failed to satisfy constraint: Member must have length less than or equal to 128"
  },
  "long_value": {
    "Code": "ValidationError",
    "HTTPStatus": 400,
    "Message": "1 validation error detected: Value 'vvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvvv' at 'tags.1.member.value' failed to satisfy constraint: Member must have length less than or equal to 256"
  },
  "no_tags": {
    "Code": "ValidationError",
    "HTTPStatus": 400,
    "Message": "1 validation error detected: Value null at 'tags' failed to satisfy constraint: Member must not be null"
  },
  "replacement_over_quota": {
    "Code": "LimitExceeded",
    "HTTPStatus": 409,
    "Message": "Cannot exceed quota for UserTags: 50"
  },
  "tag_missing_role": {
    "Code": "NoSuchEntity",
    "HTTPStatus": 404,
    "Message": "The role with name iam-missing cannot be found."
  },
  "tag_missing_user": {
    "Code": "NoSuchEntity",
    "HTTPStatus": 404,
    "Message": "The user with name iam-missing cannot be found."
  },
  "too_many_in_a_request": {
    "Code": "ValidationError",
    "HTTPStatus": 400,
    "Message": "1 validation error detected: Value '[Tag(key=k, value=v), Tag(key=kk, value=v), Tag(key=kkk, value=v), Tag(key=kkkk, value=v), Tag(key=kkkkk, value=v), Tag(key=kkkkkk, value=v), Tag(key=kkkkkkk, value=v), Tag(key=kkkkkkkk, value=v), Tag(key=kkkkkkkkk, value=v), Tag(key=kkkkkkkkkk, value=v), Tag(key=kkkkkkkkkkk, value=v), Tag(key=kkkkkkkkkkkk, value=v), Tag(key=kkkkkkkkkkkkk, value=v), Tag(key=kkkkkkkkkkkkkk, value=v), Tag(key=kkkkkkkkkkkkkkk, value=v), Tag(key=kkkkkkkkkkkkkkkk, value=v), Tag(key=kkkkkkkkkkkkkkkkk, value=v), Tag(key=kkkkkkkkkkkkkkkkkk, value=v), Tag(key=kkkkkkkkkkkkkkkkkkk, value=v), Tag(key=kkkkkkkkkkkkkkkkkkkk, value=v), Tag(key=kkkkkkkkkkkkkkkkkkkkk, value=v), Tag(key=kkkkkkkkkkkkkkkkkkkkkk, value=v), Tag(key=kkkkkkkkkkkkkkkkkkkkkkk, value=v), Tag(key=kkkkkkkkkkkkkkkkkkkkkkkk, value=v), Tag(key=kkkkkkkkkkkkkkkkkkkkkkkkk, value=v), Tag(key=kkkkkkkkkkkkkkkkkkkkkkkkkk, value=v), Tag(key=kkkkkkkkkkkkkkkkkkkkkkkkkkk, value=v), Tag(key=kkkkkkkkkkkkkkkkkkkkkkkkkkkk, value=v), Tag(key=kkkkkkkkkkkkkkkkkkkkkkkkkkkkk, value=v), Tag(key=kkkkkkkkkkkkkkkkkkkkkkkkkkkkkk, value=v), Tag(key=kkkkkkkkkkkkkkkkkkkkkkkkkkkkkkk, value=v), Tag(key=kkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkk, value=v), Tag(key=kkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkk, value=v), Tag(key=kkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkk, value=v), Tag(key=kkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkk, value=v), Tag(key=kkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkk, value=v), Tag(key=kkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkk, value=v), Tag(key=kkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkk, value=v), Tag(key=kkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkk, value=v), Tag(key=kkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkk, value=v), Tag(key=kkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkk, value=v), Tag(key=kkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkk, value=v), Tag(key=kkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkk, value=v), Tag(key=kkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkk, value=v), Tag(key=kkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkk, value=v), Tag(key=kkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkk, value=v), Tag(key=kkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkk, value=v), Tag(key=kkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkk, value=v), Tag(key=kkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkk, value=v), Tag(key=a, value=1), Tag(key=b, value=2)]' at 'tags' failed to satisfy constraint: Member must have length less than or equal to 50"
  },
  "untag_missing_role": {
    "Code": "NoSuchEntity",
    "HTTPStatus": 404,
    "Message": "The role with name iam-missing cannot be found."
  },
  "untag_missing_user": {
    "Code": "NoSuchEntity",
    "HTTPStatus": 404,
    "Message": "The user with name iam-missing cannot be found."
  },
  "untag_no_keys": {
    "Code": "ValidationError",
    "HTTPStatus": 400,
    "Message": "1 validation error detected: Value null at 'tagKeys' failed to satisfy constraint: Member must not be null"
  }
}