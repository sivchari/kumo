{
  "FromTemplate": "ami-from-parameter",
  "ByVersion": "ami-from-parameter",
  "Refused": {
    "resolve:ssm:/it-lt/alias/ami:2": {
      "Code": "InvalidParameterValue",
      "Message": "The image ID resolve:ssm:/it-lt/alias/ami:2 cannot be resolved: only the latest version of a parameter is kept, and no labels"
    },
    "resolve:ssm:/it-lt/alias/missing": {
      "Code": "InvalidParameterValue",
      "Message": "The image ID resolve:ssm:/it-lt/alias/missing cannot be resolved: failed to get parameter /it-lt/alias/missing: Parameter /it-lt/alias/missing not found."
    },
    "resolve:ssm:/it-lt/alias/text": {
      "Code": "InvalidParameterValue",
      "Message": "The image ID resolve:ssm:/it-lt/alias/text cannot be resolved: the parameter does not hold an AMI ID"
    },
    "resolve:ssm:arn:aws:ssm:us-east-1:000000000000:parameter/it-lt/alias/ami": {
      "Code": "InvalidParameterValue",
      "Message": "The image ID resolve:ssm:arn:aws:ssm:us-east-1:000000000000:parameter/it-lt/alias/ami cannot be resolved: parameter ARNs are not supported"
    }
  }
}