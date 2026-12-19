resource "aws_iam_user" "member" {
  name = "tf-iam_group-member"
}

resource "aws_iam_user" "other" {
  name = "tf-iam_group-other"
}

resource "aws_iam_group" "demo" {
  name = "tf-iam_group-demo"
  path = "/tf-iam_group/"
}

resource "aws_iam_group" "second" {
  name = "tf-iam_group-second"
}

# Owns the whole member list of the demo group.
resource "aws_iam_group_membership" "demo" {
  name  = "tf-iam_group-membership"
  group = aws_iam_group.demo.name
  users = [aws_iam_user.member.name, aws_iam_user.other.name]
}

# Manages one user's membership of a different group, so the two membership
# resources never claim the same group.
resource "aws_iam_user_group_membership" "second" {
  user   = aws_iam_user.member.name
  groups = [aws_iam_group.second.name]
}

resource "aws_iam_policy" "read" {
  name = "tf-iam_group-read"

  policy = jsonencode({
    Version = "2012-10-17"
    Statement = [{
      Effect   = "Allow"
      Action   = "s3:GetObject"
      Resource = "*"
    }]
  })
}

resource "aws_iam_group_policy_attachment" "read" {
  group      = aws_iam_group.demo.name
  policy_arn = aws_iam_policy.read.arn
}

resource "aws_iam_group_policy" "inline" {
  name  = "tf-iam_group-inline"
  group = aws_iam_group.demo.name

  policy = jsonencode({
    Version = "2012-10-17"
    Statement = [{
      Effect   = "Allow"
      Action   = "s3:ListBucket"
      Resource = "arn:aws:s3:::tf-iam-group-bucket+1"
    }]
  })
}

# Read the group back through the data source and fail the plan hard if the
# path, id or member list that kumo reports do not match what was created.
data "aws_iam_group" "demo" {
  group_name = aws_iam_group.demo.name

  depends_on = [aws_iam_group_membership.demo]

  lifecycle {
    postcondition {
      condition     = self.path == "/tf-iam_group/"
      error_message = "expected path /tf-iam_group/, got ${self.path}"
    }

    postcondition {
      condition     = substr(self.group_id, 0, 4) == "AGPA"
      error_message = "expected a group id starting with AGPA, got ${self.group_id}"
    }

    postcondition {
      condition     = toset([for u in self.users : u.user_name]) == toset([aws_iam_user.member.name, aws_iam_user.other.name])
      error_message = "expected both users in the group, got ${jsonencode(self.users)}"
    }
  }
}

# AttachGroupPolicy has to be reflected in the policy's attachment count.
data "aws_iam_policy" "read" {
  arn = aws_iam_policy.read.arn

  depends_on = [aws_iam_group_policy_attachment.read]

  lifecycle {
    postcondition {
      condition     = self.attachment_count == 1
      error_message = "expected the policy attached once, got ${self.attachment_count}"
    }
  }
}
