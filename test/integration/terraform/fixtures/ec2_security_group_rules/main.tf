# Standalone security group rules. aws_vpc_security_group_ingress_rule and
# aws_vpc_security_group_egress_rule create a rule with
# Authorize*SecurityGroup*, read it back by its sgr- ID through
# DescribeSecurityGroupRules and delete it by that ID, so the ID kumo hands out
# must be stable. The data sources and postconditions fail the plan hard (a
# check block would only warn) and pin what the provider reads back.
resource "aws_vpc" "demo" {
  cidr_block = "10.43.0.0/16"

  tags = {
    Name = "tf-ec2-security-group-rules-vpc"
  }
}

resource "aws_security_group" "web" {
  name        = "tf-ec2-security-group-rules-web"
  description = "web tier"
  vpc_id      = aws_vpc.demo.id
}

resource "aws_security_group" "db" {
  name        = "tf-ec2-security-group-rules-db"
  description = "database tier"
  vpc_id      = aws_vpc.demo.id
}

resource "aws_vpc_security_group_ingress_rule" "web_https_v4" {
  security_group_id = aws_security_group.web.id
  description       = "HTTPS from private ranges"
  cidr_ipv4         = "10.0.0.0/8"
  ip_protocol       = "tcp"
  from_port         = 443
  to_port           = 443

  tags = {
    Name = "tf-ec2-security-group-rules-https-v4"
  }
}

resource "aws_vpc_security_group_ingress_rule" "web_https_v6" {
  security_group_id = aws_security_group.web.id
  description       = "HTTPS over IPv6"
  cidr_ipv6         = "2001:db8::/32"
  ip_protocol       = "tcp"
  from_port         = 443
  to_port           = 443

  tags = {
    Name = "tf-ec2-security-group-rules-https-v6"
  }
}

resource "aws_vpc_security_group_ingress_rule" "db_postgres" {
  security_group_id = aws_security_group.db.id
  description       = "PostgreSQL from the web subnet"
  cidr_ipv4         = "10.43.1.0/24"
  ip_protocol       = "tcp"
  from_port         = 5432
  to_port           = 5432
}

# The provider reads a referenced group back as "<owner>/<group id>" and only
# drops the owner when it equals its own account ID, which it resolves through
# STS GetCallerIdentity. So this rule stays free of plan drift only while the
# owner kumo reports for the group matches the account STS reports.
resource "aws_vpc_security_group_ingress_rule" "db_from_web" {
  security_group_id            = aws_security_group.db.id
  description                  = "PostgreSQL from the web tier"
  referenced_security_group_id = aws_security_group.web.id
  ip_protocol                  = "tcp"
  from_port                    = 5432
  to_port                      = 5432
}

resource "aws_vpc_security_group_egress_rule" "web_dns" {
  security_group_id = aws_security_group.web.id
  description       = "DNS inside the VPC"
  cidr_ipv4         = aws_vpc.demo.cidr_block
  ip_protocol       = "udp"
  from_port         = 53
  to_port           = 53
}

resource "aws_vpc_security_group_egress_rule" "web_postgres" {
  security_group_id = aws_security_group.web.id
  cidr_ipv4         = "10.43.2.0/24"
  ip_protocol       = "tcp"
  from_port         = 5432
  to_port           = 5432
}

data "aws_vpc_security_group_rule" "https_v4" {
  security_group_rule_id = aws_vpc_security_group_ingress_rule.web_https_v4.id

  lifecycle {
    postcondition {
      condition = (
        startswith(self.security_group_rule_id, "sgr-")
        && self.security_group_id == aws_security_group.web.id
        && !self.is_egress
        && self.cidr_ipv4 == "10.0.0.0/8"
        && self.ip_protocol == "tcp"
        && self.from_port == 443
        && self.to_port == 443
        && self.description == "HTTPS from private ranges"
        && self.tags["Name"] == "tf-ec2-security-group-rules-https-v4"
      )
      error_message = "unexpected ingress rule read-back: ${jsonencode(self)}"
    }
  }
}

data "aws_vpc_security_group_rule" "web_postgres" {
  security_group_rule_id = aws_vpc_security_group_egress_rule.web_postgres.id

  lifecycle {
    postcondition {
      condition = (
        self.is_egress
        && self.security_group_id == aws_security_group.web.id
        && self.cidr_ipv4 == "10.43.2.0/24"
        && self.from_port == 5432
        && self.to_port == 5432
      )
      error_message = "unexpected egress rule read-back: ${jsonencode(self)}"
    }
  }
}

# The web group holds exactly the two ingress and two egress rules above.
data "aws_vpc_security_group_rules" "web" {
  filter {
    name   = "group-id"
    values = [aws_security_group.web.id]
  }

  depends_on = [
    aws_vpc_security_group_ingress_rule.web_https_v4,
    aws_vpc_security_group_ingress_rule.web_https_v6,
    aws_vpc_security_group_egress_rule.web_dns,
    aws_vpc_security_group_egress_rule.web_postgres,
  ]

  lifecycle {
    postcondition {
      condition     = length(self.ids) == 4
      error_message = "expected 4 rules on the web group, got ${jsonencode(self.ids)}"
    }
  }
}

data "aws_vpc_security_group_rule" "db_from_web" {
  security_group_rule_id = aws_vpc_security_group_ingress_rule.db_from_web.id

  lifecycle {
    postcondition {
      condition = (
        self.security_group_id == aws_security_group.db.id
        && self.referenced_security_group_id == aws_security_group.web.id
        && self.from_port == 5432
      )
      error_message = "unexpected referenced-group rule read-back: ${jsonencode(self)}"
    }
  }
}

output "https_v4_cidr" {
  value = data.aws_vpc_security_group_rule.https_v4.cidr_ipv4
}
