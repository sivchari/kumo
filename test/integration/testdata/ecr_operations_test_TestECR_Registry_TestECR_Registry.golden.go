{
  "delete": "ok",
  "get": "000000000000 {\"Version\":\"2012-10-17\",\"Statement\":[{\"Sid\":\"pull\",\"Effect\":\"Allow\",\"Principal\":{\"Service\":\"lambda.amazonaws.com\"},\"Action\":[\"ecr:BatchGetImage\"]}]}",
  "get after delete": "RegistryPolicyNotFoundException 400",
  "get without a policy": "RegistryPolicyNotFoundException 400",
  "put": "ok",
  "put no policy": "InvalidParameterException 400: Invalid parameter at 'PolicyText' failed to satisfy constraint: 'Invalid registry policy provided'",
  "registry": "000000000000",
  "replication rules": 0
}