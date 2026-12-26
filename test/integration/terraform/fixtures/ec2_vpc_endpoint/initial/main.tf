# A gateway endpoint in a route table and an interface endpoint in a subnet. The
# update step adds a route table, a subnet and replaces the security group and
# policy; the destroy at the end needs both endpoints gone before the VPC.
resource "aws_vpc" "demo" {
  cidr_block           = "10.56.0.0/16"
  enable_dns_hostnames = true

  tags = {
    Name = "tf-ec2_vpc_endpoint-demo"
  }
}

resource "aws_subnet" "a" {
  vpc_id            = aws_vpc.demo.id
  cidr_block        = "10.56.1.0/24"
  availability_zone = "us-east-1a"

  tags = {
    Name = "tf-ec2_vpc_endpoint-a"
  }
}

resource "aws_subnet" "b" {
  vpc_id            = aws_vpc.demo.id
  cidr_block        = "10.56.2.0/24"
  availability_zone = "us-east-1b"

  tags = {
    Name = "tf-ec2_vpc_endpoint-b"
  }
}

resource "aws_route_table" "a" {
  vpc_id = aws_vpc.demo.id

  tags = {
    Name = "tf-ec2_vpc_endpoint-a"
  }
}

resource "aws_route_table" "b" {
  vpc_id = aws_vpc.demo.id

  tags = {
    Name = "tf-ec2_vpc_endpoint-b"
  }
}

resource "aws_security_group" "first" {
  name   = "tf-ec2_vpc_endpoint-first"
  vpc_id = aws_vpc.demo.id
}

resource "aws_security_group" "second" {
  name   = "tf-ec2_vpc_endpoint-second"
  vpc_id = aws_vpc.demo.id
}

resource "aws_vpc_endpoint" "s3" {
  vpc_id          = aws_vpc.demo.id
  service_name    = "com.amazonaws.us-east-1.s3"
  route_table_ids = [aws_route_table.a.id]

  tags = {
    Name = "tf-ec2_vpc_endpoint-s3"
  }
}

resource "aws_vpc_endpoint" "ssm" {
  vpc_id              = aws_vpc.demo.id
  service_name        = "com.amazonaws.us-east-1.ssm"
  vpc_endpoint_type   = "Interface"
  subnet_ids          = [aws_subnet.a.id]
  security_group_ids  = [aws_security_group.first.id]
  private_dns_enabled = true

  tags = {
    Name = "tf-ec2_vpc_endpoint-ssm"
  }
}

data "aws_vpc_endpoint" "s3" {
  vpc_id       = aws_vpc.demo.id
  service_name = aws_vpc_endpoint.s3.service_name

  lifecycle {
    postcondition {
      condition     = self.id == aws_vpc_endpoint.s3.id && self.prefix_list_id != "" && length(self.cidr_blocks) > 0
      error_message = "The gateway endpoint did not read back with its prefix list."
    }
  }
}
