{
  "at_sign": {
    "Code": "ValidationException",
    "Message": "Parameter name: can't be prefixed with \"ssm\" (case-insensitive). If formed as a path, it can consist of sub-paths divided by slash symbol; each sub-path can be formed as a mix of letters, numbers and the following 3 symbols .-_"
  },
  "aws_name": {
    "Code": "ValidationException",
    "Message": "Parameter name: can't be prefixed with \"aws\" or \"ssm\" (case-insensitive)."
  },
  "aws_path": {
    "Code": "AccessDeniedException",
    "Message": "No access to reserved parameter name: aws/zz-refused."
  },
  "key_for_a_string": {
    "Code": "ValidationException",
    "Message": "KeyId is required for SecureString type parameter only."
  },
  "key_for_overwrite": {
    "Code": "ValidationException",
    "Message": "KeyId is required for SecureString type parameter only."
  },
  "large_advanced": {
    "Code": "ValidationException",
    "Message": "The specified parameter value is too large. Advanced-tier parameters support a maximum parameter value of 8192 characters."
  },
  "large_overwrite": {
    "Code": "ValidationException",
    "Message": "Standard tier parameters support a maximum parameter value of 4096 characters. To create a larger parameter value, upgrade the parameter to use the advanced-parameter tier."
  },
  "large_standard": {
    "Code": "ValidationException",
    "Message": "Standard tier parameters support a maximum parameter value of 4096 characters. To create a larger parameter value, upgrade the parameter to use the advanced-parameter tier."
  },
  "long_description": {
    "Code": "ValidationException",
    "Message": "1 validation error detected: Value at 'description' failed to satisfy constraint: Member must have length less than or equal to 1024"
  },
  "long_name": {
    "Code": "ValidationException",
    "Message": "1 validation error detected: Value at 'name' failed to satisfy constraint: Member must have length less than or equal to 2048"
  },
  "no_type": {
    "Code": "ValidationException",
    "Message": "A parameter type is required when you create a parameter."
  },
  "sixteen_levels": {
    "Code": "HierarchyLevelLimitExceededException",
    "Message": "A hierarchy can have a maximum of 15 levels."
  },
  "space": {
    "Code": "ValidationException",
    "Message": "Parameter name: can't be prefixed with \"ssm\" (case-insensitive). If formed as a path, it can consist of sub-paths divided by slash symbol; each sub-path can be formed as a mix of letters, numbers and the following 3 symbols .-_"
  },
  "ssm_name": {
    "Code": "ValidationException",
    "Message": "Parameter name: can't be prefixed with \"aws\" or \"ssm\" (case-insensitive)."
  },
  "ssm_path": {
    "Code": "ValidationException",
    "Message": "Parameter name: can't be prefixed with \"ssm\" (case-insensitive). If formed as a path, it can consist of sub-paths divided by slash symbol; each sub-path can be formed as a mix of letters, numbers and the following 3 symbols .-_"
  },
  "unknown_tier": {
    "Code": "ValidationException",
    "Message": "1 validation error detected: Value 'Gold' at 'tier' failed to satisfy constraint: Member must satisfy enum value set: [Standard, Advanced, Intelligent-Tiering]"
  },
  "unknown_type": {
    "Code": "ValidationException",
    "Message": "1 validation error detected: Value 'Bogus' at 'type' failed to satisfy constraint: Member must satisfy enum value set: [SecureString, StringList, String]"
  }
}