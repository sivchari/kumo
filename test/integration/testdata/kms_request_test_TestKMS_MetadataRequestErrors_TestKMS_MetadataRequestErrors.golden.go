{
  "alias_prefix_only": {
    "Code": "InvalidAliasNameException",
    "Message": "Alias name alias/ is not valid."
  },
  "alias_reserved_for_aws": {
    "Code": "InvalidAliasNameException",
    "Message": "Alias names that begin with alias/aws/ are reserved for AWS managed keys."
  },
  "alias_with_space": {
    "Code": "InvalidAliasNameException",
    "Message": "Alias name alias/has space is not valid."
  },
  "alias_without_prefix": {
    "Code": "InvalidAliasNameException",
    "Message": "Alias must begin with 'alias/'"
  },
  "create_key_bad_policy": {
    "Code": "MalformedPolicyDocumentException",
    "Message": "The policy is not a JSON object."
  },
  "create_key_reserved_tag": {
    "Code": "TagException",
    "Message": "Tags beginning with aws: are reserved."
  },
  "get_other_policy_name": {
    "Code": "NotFoundException",
    "Message": "No such policy exists: other."
  },
  "policy_empty_principal": {
    "Code": "MalformedPolicyDocumentException",
    "Message": "Every statement of a key policy needs a principal."
  },
  "policy_empty_statements": {
    "Code": "MalformedPolicyDocumentException",
    "Message": "The policy has no statement."
  },
  "policy_not_json": {
    "Code": "MalformedPolicyDocumentException",
    "Message": "The policy is not a JSON object."
  },
  "policy_unknown_effect": {
    "Code": "MalformedPolicyDocumentException",
    "Message": "The Effect of a statement must be Allow or Deny."
  },
  "policy_unknown_version": {
    "Code": "MalformedPolicyDocumentException",
    "Message": "The policy has an invalid Version."
  },
  "policy_without_principal": {
    "Code": "MalformedPolicyDocumentException",
    "Message": "Every statement of a key policy needs a principal."
  },
  "policy_without_statement": {
    "Code": "MalformedPolicyDocumentException",
    "Message": "The policy has no statement."
  },
  "put_other_policy_name": {
    "Code": "ValidationException",
    "Message": "The only valid value for PolicyName is default."
  },
  "tag_duplicate_keys": {
    "Code": "TagException",
    "Message": "Duplicate tag keys."
  },
  "tag_empty_key": {
    "Code": "ValidationException",
    "Message": "1 validation error detected: TagKey must have length between 1 and 128."
  },
  "tag_long_value": {
    "Code": "ValidationException",
    "Message": "1 validation error detected: TagValue must have length between 0 and 256."
  },
  "tag_reserved_prefix": {
    "Code": "TagException",
    "Message": "Tags beginning with aws: are reserved."
  },
  "tag_too_many": {
    "Code": "LimitExceededException",
    "Message": "A KMS key can have no more than 50 tags."
  }
}