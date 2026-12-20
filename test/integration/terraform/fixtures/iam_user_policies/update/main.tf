resource "aws_iam_user" "demo" {
  name = "tf-iam_user_policies-demo"
  path = "/tf-iam_user_policies/"

  # Owner is removed (UntagUser) and Environment changed (TagUser).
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

# The document changes, so the provider calls PutUserPolicy again.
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

# Activated, so the provider calls UpdateAccessKey a second time.
resource "aws_iam_access_key" "demo" {
  user   = aws_iam_user.demo.name
  status = "Active"
}

# Renamed and moved in place through UpdateUser. The tags stay as they are:
# the provider tags a renamed user before it renames it, which IAM rejects.
resource "aws_iam_user" "renamed" {
  name = "tf-iam_user_policies-after"
  path = "/tf-iam_user_policies/moved/"

  tags = {
    Environment = "test"
  }
}

# Owner is removed, which makes the provider call UntagRole.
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

# The provider does not refresh the ARN of a user it has just renamed, so the
# renamed user is read through a data source instead.
data "aws_iam_user" "renamed" {
  user_name = aws_iam_user.renamed.name
}

# The values below are read back from kumo after the updates, so they prove
# that the rename, the move and the tag changes took effect.
output "renamed_arn" {
  value = data.aws_iam_user.renamed.arn
}

output "renamed_tags" {
  value = jsonencode(aws_iam_user.renamed.tags_all)
}

output "demo_tags" {
  value = jsonencode(aws_iam_user.demo.tags_all)
}

output "role_tags" {
  value = jsonencode(aws_iam_role.tagged.tags_all)
}
