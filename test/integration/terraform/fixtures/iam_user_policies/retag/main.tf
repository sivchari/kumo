resource "aws_iam_user" "demo" {
  name = "tf-iam_user_policies-demo"
  path = "/tf-iam_user_policies/"

  tags = {
    Environment = "prod"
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
      Action   = ["s3:ListBucket", "s3:GetBucketLocation"]
      Resource = "arn:aws:s3:::tf-iam-user-policies-bucket+1"
    }]
  })
}

resource "aws_iam_user_login_profile" "demo" {
  user                    = aws_iam_user.demo.name
  password_length         = 24
  password_reset_required = true
}

resource "aws_iam_access_key" "demo" {
  user   = aws_iam_user.demo.name
  status = "Active"
}

# The user is already renamed, so TagUser and UntagUser find it by its new name.
resource "aws_iam_user" "renamed" {
  name = "tf-iam_user_policies-after"
  path = "/tf-iam_user_policies/moved/"

  tags = {
    Environment = "prod"
    Team        = "platform"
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
    Name = "tf-iam_user_policies"
  }
}

output "renamed_tags" {
  value = jsonencode(aws_iam_user.renamed.tags_all)
}
