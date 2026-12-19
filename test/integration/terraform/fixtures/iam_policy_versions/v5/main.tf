resource "aws_iam_policy" "demo" {
  name        = "tf-iam_policy_versions-demo"
  description = "kumo terraform e2e"

  policy = jsonencode({
    Version = "2012-10-17"
    Statement = [{
      Effect   = "Allow"
      Action   = "s3:GetBucketLocation"
      Resource = "*"
    }]
  })
}

# Read the policy back through its default version. depends_on defers the
# read to apply time, after the update, so a stale default version fails here.
data "aws_iam_policy" "demo" {
  arn = aws_iam_policy.demo.arn

  depends_on = [aws_iam_policy.demo]

  lifecycle {
    postcondition {
      condition     = jsondecode(self.policy).Statement[0].Action == "s3:GetBucketLocation"
      error_message = "expected the default version to allow s3:GetBucketLocation, got ${self.policy}"
    }
  }
}
