{
  "delete again": "RepositoryPolicyNotFoundException 400",
  "delete answers": "{\"Version\":\"2012-10-17\",\"Statement\":[{\"Sid\":\"pull\",\"Effect\":\"Allow\",\"Principal\":{\"Service\":\"lambda.amazonaws.com\"},\"Action\":[\"ecr:BatchGetImage\"]}]}",
  "get": "{\"Version\":\"2012-10-17\",\"Statement\":[{\"Sid\":\"pull\",\"Effect\":\"Allow\",\"Principal\":{\"Service\":\"lambda.amazonaws.com\"},\"Action\":[\"ecr:BatchGetImage\"]}]}",
  "get after a refused set": "RepositoryPolicyNotFoundException 400",
  "get after delete": "RepositoryPolicyNotFoundException 400",
  "get of a missing repository": "RepositoryNotFoundException 400",
  "get without a policy": "RepositoryPolicyNotFoundException 400",
  "set": "ok",
  "set no policy": "InvalidParameterException 400: Invalid parameter at 'PolicyText' failed to satisfy constraint: 'Invalid repository policy provided'"
}