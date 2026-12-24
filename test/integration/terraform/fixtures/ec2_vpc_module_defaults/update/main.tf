# Changes from the initial step: the default security group gets an inbound rule
# from itself and an outbound rule, and the default route table another tag.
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
