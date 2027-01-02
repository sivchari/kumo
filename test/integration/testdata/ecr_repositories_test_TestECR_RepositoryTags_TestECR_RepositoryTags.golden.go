{
  "1 created": {
    "env": "dev",
    "owner": "a"
  },
  "2 tag": "ok",
  "2 tagged": {
    "env": "prod",
    "owner": "a",
    "team": ""
  },
  "3 untag": "ok",
  "3 untagged": {
    "env": "prod",
    "team": ""
  },
  "4 after the refusals": {
    "env": "prod",
    "team": ""
  },
  "at the limits": "ok",
  "create with a bad tag": "InvalidTagParameterException 400: Tag parameters are invalid",
  "describe after the refused create": "RepositoryNotFoundException 400: The repository with name 'test-ecr-tags-refused' does not exist in the registry with id '000000000000'",
  "refused": {
    "key of 129": "InvalidTagParameterException 400: Tag parameters are invalid",
    "more than 50": "TooManyTagsException 400: The number of tags exceeds the limit",
    "no key": "InvalidTagParameterException 400: Tag parameters are invalid",
    "not a repository ARN": "InvalidParameterException 400: Invalid parameter at 'resourceArn' failed to satisfy constraint: 'must be the ARN of a repository'",
    "repository elsewhere": "RepositoryNotFoundException 400: The repository with name 'test-ecr-tags' does not exist in the registry with id '000000000000'",
    "reserved prefix": "InvalidTagParameterException 400: Tag parameters are invalid",
    "unknown repository": "RepositoryNotFoundException 400: The repository with name 'test-ecr-tags-absent' does not exist in the registry with id '000000000000'",
    "untag the reserved prefix": "InvalidTagParameterException 400: Tag parameters are invalid",
    "value of 257": "InvalidTagParameterException 400: Tag parameters are invalid"
  }
}