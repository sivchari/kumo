{
  "delete_unknown": {
    "Code": "InvalidGatewayID.NotFound",
    "Message": "The gateway ID 'eigw-0123456789abcdef0' does not exist"
  },
  "second_in_vpc": {
    "Code": "ResourceLimitExceeded",
    "Message": "The vpc RESOURCE_ID already has an egress-only internet gateway attached"
  },
  "token_of_another_vpc": {
    "Code": "IdempotentParameterMismatch",
    "Message": "A request with the same client token was made with different parameters."
  },
  "too_few_results": {
    "Code": "InvalidParameterValue",
    "Message": "Value (4) for parameter maxResults is invalid. Expecting a value between 5 and 255."
  },
  "unknown_filter": {
    "Code": "InvalidParameterValue",
    "Message": "The filter 'vpc-id' is invalid"
  },
  "unknown_vpc": {
    "Code": "InvalidVpcID.NotFound",
    "Message": "The vpc ID 'vpc-0123456789abcdef0' does not exist"
  }
}