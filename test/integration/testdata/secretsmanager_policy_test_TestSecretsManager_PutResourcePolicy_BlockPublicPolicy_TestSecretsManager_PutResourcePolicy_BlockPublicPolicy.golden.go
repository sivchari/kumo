{
  "ARN": "arn:aws:secretsmanager:us-east-1:000000000000:secret:sm-block-public-policy-773260",
  "Name": "sm-block-public-policy",
  "ResourcePolicy": "{\"Version\":\"2012-10-17\",\"Statement\":[{\"Effect\":\"Allow\",\"Principal\":\"*\",\"Action\":\"secretsmanager:GetSecretValue\",\"Resource\":\"*\",\"Condition\":{\"StringEquals\":{\"aws:SourceVpc\":\"vpc-12345678\"}}}]}",
  "ResultMetadata": {}
}