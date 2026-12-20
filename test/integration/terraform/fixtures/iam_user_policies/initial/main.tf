resource "aws_iam_user" "demo" {
  name = "tf-iam_user_policies-demo"
  path = "/tf-iam_user_policies/"

  tags = {
    Environment = "test"
    Owner       = "team-a"
  }
}

resource "aws_iam_policy" "read" {
  name = "tf-iam_user_policies-read"

  policy = jsonencode({
    Version = "2012-10-17"
    Statement = [{
      Effect   = "Allow"
      Action   = "s3:GetObject"
      Resource = "*"
    }]
  })
}

# Read back through ListAttachedUserPolicies.
resource "aws_iam_user_policy_attachment" "read" {
  user       = aws_iam_user.demo.name
  policy_arn = aws_iam_policy.read.arn
}

resource "aws_iam_user_policy" "inline" {
  name = "tf-iam_user_policies-inline"
  user = aws_iam_user.demo.name

  policy = jsonencode({
    Version = "2012-10-17"
    Statement = [{
      Effect   = "Allow"
      Action   = "s3:ListBucket"
      Resource = "arn:aws:s3:::tf-iam-user-policies-bucket+1"
    }]
  })
}

resource "aws_iam_user_login_profile" "demo" {
  user                    = aws_iam_user.demo.name
  password_length         = 24
  password_reset_required = true
}

# Created inactive, so the provider has to call UpdateAccessKey.
resource "aws_iam_access_key" "demo" {
  user   = aws_iam_user.demo.name
  status = "Inactive"
}

# A user without dependents, renamed in place by the next step.
resource "aws_iam_user" "renamed" {
  name = "tf-iam_user_policies-before"

  tags = {
    Environment = "test"
  }
}

resource "aws_iam_role" "tagged" {
  name = "tf-iam_user_policies-role"

  assume_role_policy = jsonencode({
    Version = "2012-10-17"
    Statement = [{
      Effect    = "Allow"
      Action    = "sts:AssumeRole"
      Principal = { Service = "ec2.amazonaws.com" }
    }]
  })

  tags = {
    Name  = "tf-iam_user_policies"
    Owner = "team-a"
  }
}

# AttachUserPolicy has to be reflected in the policy's attachment count.
data "aws_iam_policy" "read" {
  arn = aws_iam_policy.read.arn

  depends_on = [aws_iam_user_policy_attachment.read]

  lifecycle {
    postcondition {
      condition     = self.attachment_count == 1
      error_message = "expected the policy attached once, got ${self.attachment_count}"
    }
  }
}
