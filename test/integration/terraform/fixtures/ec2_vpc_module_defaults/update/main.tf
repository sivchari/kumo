# Changes from the initial step: the default security group gets rules, the
# default route table another tag, a rule of the default network ACL is
# narrowed, the second public subnet goes back to the default ACL, a public rule
# turns into a deny, the private subnet moves to the spare ACL and the private
# ACL's rules change.
resource "aws_vpc" "this" {
  cidr_block           = "10.62.0.0/16"
  enable_dns_hostnames = true
  enable_dns_support   = true

  tags = {
    Name = "tf-ec2_vpc_module_defaults"
  }
}

resource "aws_default_security_group" "this" {
  vpc_id = aws_vpc.this.id

  ingress {
    self      = true
    protocol  = "-1"
    from_port = 0
    to_port   = 0
  }

  egress {
    protocol    = "-1"
    from_port   = 0
    to_port     = 0
    cidr_blocks = ["0.0.0.0/0"]
  }

  tags = {
    Name = "tf-ec2_vpc_module_defaults-default"
  }
}

resource "aws_default_network_acl" "this" {
  default_network_acl_id = aws_vpc.this.default_network_acl_id

  ingress {
    rule_no    = 100
    action     = "allow"
    from_port  = 443
    to_port    = 443
    protocol   = "tcp"
    cidr_block = aws_vpc.this.cidr_block
  }

  ingress {
    rule_no         = 101
    action          = "allow"
    from_port       = 0
    to_port         = 0
    protocol        = "-1"
    ipv6_cidr_block = "::/0"
  }

  egress {
    rule_no    = 100
    action     = "allow"
    from_port  = 0
    to_port    = 0
    protocol   = "-1"
    cidr_block = "0.0.0.0/0"
  }

  tags = {
    Name = "tf-ec2_vpc_module_defaults-default"
    Step = "update"
  }

  # Subnets without an ACL of their own are associated with this one.
  lifecycle {
    ignore_changes = [subnet_ids]
  }
}

resource "aws_default_route_table" "this" {
  default_route_table_id = aws_vpc.this.default_route_table_id

  timeouts {
    create = "5m"
    update = "5m"
  }

  tags = {
    Name = "tf-ec2_vpc_module_defaults-default"
    Step = "update"
  }
}

resource "aws_subnet" "public" {
  count = 2

  vpc_id            = aws_vpc.this.id
  cidr_block        = cidrsubnet(aws_vpc.this.cidr_block, 8, count.index + 1)
  availability_zone = count.index == 0 ? "us-east-1a" : "us-east-1b"

  tags = {
    Name = "tf-ec2_vpc_module_defaults-public-${count.index}"
  }
}

resource "aws_subnet" "private" {
  vpc_id            = aws_vpc.this.id
  cidr_block        = cidrsubnet(aws_vpc.this.cidr_block, 8, 11)
  availability_zone = "us-east-1a"

  tags = {
    Name = "tf-ec2_vpc_module_defaults-private"
  }
}

resource "aws_internet_gateway" "this" {
  vpc_id = aws_vpc.this.id

  tags = {
    Name = "tf-ec2_vpc_module_defaults"
  }
}

resource "aws_route_table" "public" {
  vpc_id = aws_vpc.this.id

  tags = {
    Name = "tf-ec2_vpc_module_defaults-public"
  }
}

resource "aws_route_table_association" "public" {
  count = 2

  subnet_id      = aws_subnet.public[count.index].id
  route_table_id = aws_route_table.public.id
}

resource "aws_route" "public_internet_gateway" {
  route_table_id         = aws_route_table.public.id
  destination_cidr_block = "0.0.0.0/0"
  gateway_id             = aws_internet_gateway.this.id
}

resource "aws_network_acl" "public" {
  vpc_id     = aws_vpc.this.id
  subnet_ids = [aws_subnet.public[0].id]

  tags = {
    Name = "tf-ec2_vpc_module_defaults-public"
  }
}

resource "aws_network_acl_rule" "public_inbound" {
  network_acl_id = aws_network_acl.public.id
  egress         = false
  rule_number    = 100
  rule_action    = "deny"
  protocol       = "-1"
  from_port      = 0
  to_port        = 0
  cidr_block     = "192.0.2.0/24"
}

resource "aws_network_acl_rule" "public_https" {
  network_acl_id = aws_network_acl.public.id
  egress         = false
  rule_number    = 110
  rule_action    = "allow"
  protocol       = "tcp"
  from_port      = 443
  to_port        = 443
  cidr_block     = "0.0.0.0/0"
}

resource "aws_network_acl_rule" "public_outbound" {
  network_acl_id = aws_network_acl.public.id
  egress         = true
  rule_number    = 100
  rule_action    = "allow"
  protocol       = "-1"
  from_port      = 0
  to_port        = 0
  cidr_block     = "0.0.0.0/0"
}

resource "aws_network_acl" "private" {
  vpc_id = aws_vpc.this.id

  ingress {
    rule_no    = 100
    action     = "allow"
    protocol   = "tcp"
    from_port  = 3306
    to_port    = 3306
    cidr_block = aws_vpc.this.cidr_block
  }

  egress {
    rule_no    = 100
    action     = "allow"
    protocol   = "udp"
    from_port  = 1024
    to_port    = 65535
    cidr_block = aws_vpc.this.cidr_block
  }

  tags = {
    Name = "tf-ec2_vpc_module_defaults-private"
  }
}

resource "aws_network_acl" "spare" {
  vpc_id = aws_vpc.this.id

  tags = {
    Name = "tf-ec2_vpc_module_defaults-spare"
  }
}

resource "aws_network_acl_association" "private" {
  network_acl_id = aws_network_acl.spare.id
  subnet_id      = aws_subnet.private.id
}

data "aws_security_group" "default" {
  vpc_id = aws_vpc.this.id
  name   = "default"

  depends_on = [aws_default_security_group.this]

  lifecycle {
    postcondition {
      condition     = self.id == aws_vpc.this.default_security_group_id
      error_message = "expected the default security group of the VPC, got ${self.id}"
    }
  }
}

data "aws_network_acls" "all" {
  vpc_id = aws_vpc.this.id

  depends_on = [aws_network_acl.public, aws_network_acl.private, aws_network_acl.spare]

  lifecycle {
    postcondition {
      condition     = length(self.ids) == 4 && contains(self.ids, aws_vpc.this.default_network_acl_id)
      error_message = "expected the default and three custom network ACLs, got ${join(", ", self.ids)}"
    }
  }
}
