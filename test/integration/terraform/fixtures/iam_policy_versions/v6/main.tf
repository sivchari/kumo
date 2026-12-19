resource "aws_iam_policy" "demo" {
  name        = "tf-iam_policy_versions-demo"
  description = "kumo terraform e2e"

  policy = jsonencode({
    Version = "2012-10-17"
    Statement = [{
      Effect   = "Allow"
      Action   = "s3:GetObjectTagging"
      Resource = "*"
    }]
  })
}

# This is the sixth document, so the provider has to prune the oldest version
# before creating it: a policy holds at most five. The read-back below checks
# that the pruned history still ends at the newest default version.
data "aws_iam_policy" "demo" {
  arn = aws_iam_policy.demo.arn

  depends_on = [aws_iam_policy.demo]

  lifecycle {
    postcondition {
      condition     = jsondecode(self.policy).Statement[0].Action == "s3:GetObjectTagging"
      error_message = "expected the default version to allow s3:GetObjectTagging, got ${self.policy}"
    }
  }
}
