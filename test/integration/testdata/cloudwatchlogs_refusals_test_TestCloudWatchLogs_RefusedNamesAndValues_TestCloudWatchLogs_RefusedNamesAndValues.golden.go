{
  "fourThousandDays": {
    "Status": 400,
    "Code": "InvalidParameterException",
    "Message": "Invalid retention value. Valid values are: [1, 3, 5, 7, 14, 30, 60, 90, 120, 150, 180, 365, 400, 545, 731, 1096, 1827, 2192, 2557, 2922, 3288, 3653]"
  },
  "groupTooLong": {
    "Status": 400,
    "Code": "InvalidParameterException",
    "Message": "1 validation error detected: Value at 'logGroupName' failed to satisfy constraint: Member must have length less than or equal to 512 and satisfy regular expression pattern: [\\.\\-_/#A-Za-z0-9]+"
  },
  "groupWithPunctation": {
    "Status": 400,
    "Code": "InvalidParameterException",
    "Message": "1 validation error detected: Value at 'logGroupName' failed to satisfy constraint: Member must have length less than or equal to 512 and satisfy regular expression pattern: [\\.\\-_/#A-Za-z0-9]+"
  },
  "groupWithSpace": {
    "Status": 400,
    "Code": "InvalidParameterException",
    "Message": "1 validation error detected: Value at 'logGroupName' failed to satisfy constraint: Member must have length less than or equal to 512 and satisfy regular expression pattern: [\\.\\-_/#A-Za-z0-9]+"
  },
  "madeUpToken": {
    "Status": 400,
    "Code": "InvalidParameterException",
    "Message": "The specified nextToken is invalid."
  },
  "reservedGroup": {
    "Status": 400,
    "Code": "InvalidParameterException",
    "Message": "Log groups starting with AWS/ are reserved for AWS."
  },
  "streamTooLong": {
    "Status": 400,
    "Code": "InvalidParameterException",
    "Message": "1 validation error detected: Value at 'logStreamName' failed to satisfy constraint: Member must have length less than or equal to 512 and satisfy regular expression pattern: [^:*]*"
  },
  "streamWithAsterisk": {
    "Status": 400,
    "Code": "InvalidParameterException",
    "Message": "1 validation error detected: Value at 'logStreamName' failed to satisfy constraint: Member must have length less than or equal to 512 and satisfy regular expression pattern: [^:*]*"
  },
  "streamWithColon": {
    "Status": 400,
    "Code": "InvalidParameterException",
    "Message": "1 validation error detected: Value at 'logStreamName' failed to satisfy constraint: Member must have length less than or equal to 512 and satisfy regular expression pattern: [^:*]*"
  },
  "tokenOfOtherFilters": {
    "Status": 400,
    "Code": "InvalidParameterException",
    "Message": "The specified nextToken is invalid."
  },
  "twoDays": {
    "Status": 400,
    "Code": "InvalidParameterException",
    "Message": "Invalid retention value. Valid values are: [1, 3, 5, 7, 14, 30, 60, 90, 120, 150, 180, 365, 400, 545, 731, 1096, 1827, 2192, 2557, 2922, 3288, 3653]"
  },
  "unknownClass": {
    "Status": 400,
    "Code": "InvalidParameterException",
    "Message": "1 validation error detected: Value at 'logGroupClass' failed to satisfy constraint: Member must satisfy enum value set: [STANDARD, INFREQUENT_ACCESS, DELIVERY, ESSENTIALS]"
  },
  "unknownClassFilter": {
    "Status": 400,
    "Code": "InvalidParameterException",
    "Message": "1 validation error detected: Value at 'logGroupClass' failed to satisfy constraint: Member must satisfy enum value set: [STANDARD, INFREQUENT_ACCESS, DELIVERY, ESSENTIALS]"
  }
}