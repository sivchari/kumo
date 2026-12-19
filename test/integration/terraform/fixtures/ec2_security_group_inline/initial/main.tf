# Security groups with inline rules. AWS gives every new group an allow-all
# egress rule, and aws_security_group revokes it right after creation unless the
# config declares egress itself. The "open" group declares it, the "closed"
# group does not, so the plan after apply only stays empty when kumo adds the
# default rule and the revoke finds it. The data sources fail the plan hard (a
# check block would only warn).
resource "aws_vpc" "demo" {
  cidr_block = "10.44.0.0/16"

  tags = {
    Name = "tf-ec2-security-group-inline-vpc"
  }
}

resource "aws_security_group" "open" {
  name        = "tf-ec2-security-group-inline-open"
  description = "declares its egress"
  vpc_id      = aws_vpc.demo.id

  ingress {
    description = "HTTPS from private ranges"
    from_port   = 443
    to_port     = 443
    protocol    = "tcp"
    cidr_blocks = ["10.0.0.0/8", "172.16.0.0/12"]
  }

  egress {
    from_port   = 0
    to_port     = 0
    protocol    = "-1"
    cidr_blocks = ["0.0.0.0/0"]
  }
}

resource "aws_security_group" "closed" {
  name        = "tf-ec2-security-group-inline-closed"
  description = "declares no egress"
  vpc_id      = aws_vpc.demo.id

  ingress {
    description = "SSH from the VPC"
    from_port   = 22
    to_port     = 22
    protocol    = "tcp"
    cidr_blocks = [aws_vpc.demo.cidr_block]
  }
}

# Two ingress rules (one per CIDR) and the declared egress rule.
data "aws_vpc_security_group_rules" "open" {
  filter {
    name   = "group-id"
    values = [aws_security_group.open.id]
  }

  depends_on = [aws_security_group.open]

  lifecycle {
    postcondition {
      condition     = length(self.ids) == 3
      error_message = "expected 3 rules on the open group, got ${jsonencode(self.ids)}"
    }
  }
}

# One ingress rule: the default egress rule is gone.
data "aws_vpc_security_group_rules" "closed" {
  filter {
    name   = "group-id"
    values = [aws_security_group.closed.id]
  }

  depends_on = [aws_security_group.closed]

  lifecycle {
    postcondition {
      condition     = length(self.ids) == 1
      error_message = "expected 1 rule on the closed group, got ${jsonencode(self.ids)}"
    }
  }
}
