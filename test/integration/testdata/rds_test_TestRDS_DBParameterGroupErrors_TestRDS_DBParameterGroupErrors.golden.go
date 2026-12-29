{
  "create_default_name": {
    "Code": "InvalidParameterValue",
    "HTTPStatus": 400,
    "Message": "The parameter DBParameterGroupName is not a valid identifier. Identifiers must begin with a letter; must contain only ASCII letters, digits, and hyphens; and must not end with a hyphen or contain two consecutive hyphens."
  },
  "create_disallowed_char": {
    "Code": "InvalidParameterValue",
    "HTTPStatus": 400,
    "Message": "The parameter DBParameterGroupName is not a valid identifier. Identifiers must begin with a letter; must contain only ASCII letters, digits, and hyphens; and must not end with a hyphen or contain two consecutive hyphens."
  },
  "create_double_hyphen": {
    "Code": "InvalidParameterValue",
    "HTTPStatus": 400,
    "Message": "The parameter DBParameterGroupName is not a valid identifier. Identifiers must begin with a letter; must contain only ASCII letters, digits, and hyphens; and must not end with a hyphen or contain two consecutive hyphens."
  },
  "create_duplicate": {
    "Code": "DBParameterGroupAlreadyExists",
    "HTTPStatus": 400,
    "Message": "Parameter group test-pg-errors already exists"
  },
  "create_ends_with_hyphen": {
    "Code": "InvalidParameterValue",
    "HTTPStatus": 400,
    "Message": "The parameter DBParameterGroupName is not a valid identifier. Identifiers must begin with a letter; must contain only ASCII letters, digits, and hyphens; and must not end with a hyphen or contain two consecutive hyphens."
  },
  "create_starts_with_digit": {
    "Code": "InvalidParameterValue",
    "HTTPStatus": 400,
    "Message": "The parameter DBParameterGroupName is not a valid identifier. Identifiers must begin with a letter; must contain only ASCII letters, digits, and hyphens; and must not end with a hyphen or contain two consecutive hyphens."
  },
  "create_starts_with_hyphen": {
    "Code": "InvalidParameterValue",
    "HTTPStatus": 400,
    "Message": "The parameter DBParameterGroupName is not a valid identifier. Identifiers must begin with a letter; must contain only ASCII letters, digits, and hyphens; and must not end with a hyphen or contain two consecutive hyphens."
  },
  "create_too_long": {
    "Code": "InvalidParameterValue",
    "HTTPStatus": 400,
    "Message": "The parameter DBParameterGroupName is not a valid identifier. Identifiers must begin with a letter; must contain only ASCII letters, digits, and hyphens; and must not end with a hyphen or contain two consecutive hyphens."
  },
  "create_underscore": {
    "Code": "InvalidParameterValue",
    "HTTPStatus": 400,
    "Message": "The parameter DBParameterGroupName is not a valid identifier. Identifiers must begin with a letter; must contain only ASCII letters, digits, and hyphens; and must not end with a hyphen or contain two consecutive hyphens."
  },
  "create_with_space": {
    "Code": "InvalidParameterValue",
    "HTTPStatus": 400,
    "Message": "The parameter DBParameterGroupName is not a valid identifier. Identifiers must begin with a letter; must contain only ASCII letters, digits, and hyphens; and must not end with a hyphen or contain two consecutive hyphens."
  },
  "create_without_description": {
    "Code": "MissingParameter",
    "HTTPStatus": 400,
    "Message": "The request must contain the parameter Description"
  },
  "delete_default": {
    "Code": "InvalidDBParameterGroupState",
    "HTTPStatus": 400,
    "Message": "Cannot delete a default parameter group."
  },
  "delete_missing": {
    "Code": "DBParameterGroupNotFound",
    "HTTPStatus": 404,
    "Message": "DBParameterGroup not found: test-pg-errors-missing"
  },
  "describe_missing": {
    "Code": "DBParameterGroupNotFound",
    "HTTPStatus": 404,
    "Message": "DBParameterGroup not found: test-pg-errors-missing"
  },
  "describe_parameters_invalid_source": {
    "Code": "InvalidParameterValue",
    "HTTPStatus": 400,
    "Message": "Invalid value \"bogus\" for Source. Valid values are user, system, engine-default."
  },
  "describe_parameters_missing": {
    "Code": "DBParameterGroupNotFound",
    "HTTPStatus": 404,
    "Message": "DBParameterGroup not found: test-pg-errors-missing"
  },
  "modify_default": {
    "Code": "InvalidDBParameterGroupState",
    "HTTPStatus": 400,
    "Message": "Cannot modify a default parameter group."
  },
  "modify_invalid_apply_method": {
    "Code": "InvalidParameterValue",
    "HTTPStatus": 400,
    "Message": "Invalid value \"later\" for ApplyMethod. Valid values are immediate, pending-reboot."
  },
  "modify_missing": {
    "Code": "DBParameterGroupNotFound",
    "HTTPStatus": 404,
    "Message": "DBParameterGroup not found: test-pg-errors-missing"
  },
  "modify_too_many": {
    "Code": "InvalidParameterValue",
    "HTTPStatus": 400,
    "Message": "Cannot modify more than 20 parameters in a single request"
  },
  "modify_without_apply_method": {
    "Code": "MissingParameter",
    "HTTPStatus": 400,
    "Message": "The request must contain the parameter ApplyMethod"
  },
  "modify_without_name": {
    "Code": "MissingParameter",
    "HTTPStatus": 400,
    "Message": "The request must contain the parameter ParameterName"
  },
  "modify_without_value": {
    "Code": "MissingParameter",
    "HTTPStatus": 400,
    "Message": "The request must contain the parameter ParameterValue"
  },
  "reset_default": {
    "Code": "InvalidDBParameterGroupState",
    "HTTPStatus": 400,
    "Message": "Cannot reset a default parameter group."
  },
  "reset_missing": {
    "Code": "DBParameterGroupNotFound",
    "HTTPStatus": 404,
    "Message": "DBParameterGroup not found: test-pg-errors-missing"
  },
  "reset_too_many": {
    "Code": "InvalidParameterValue",
    "HTTPStatus": 400,
    "Message": "Cannot modify more than 20 parameters in a single request"
  },
  "reset_without_name": {
    "Code": "MissingParameter",
    "HTTPStatus": 400,
    "Message": "The request must contain the parameter ParameterName"
  }
}