# Changes from the initial step: a public route moves to the NAT gateway and one
# is added, the private default route moves to the internet gateway and the
# extra one is deleted, the private subnet moves to the public route table, and
# the private route table becomes the main one.
resource "aws_vpc" "demo" {
  cidr_block = "10.48.0.0/16"

  tags = {
    Name = "tf-ec2_vpc_network-demo"
  }
}

resource "aws_subnet" "public" {
  vpc_id            = aws_vpc.demo.id
  cidr_block        = "10.48.1.0/24"
  availability_zone = "us-east-1a"

  tags = {
    Name = "tf-ec2_vpc_network-public"
  }
}

resource "aws_subnet" "private" {
  vpc_id            = aws_vpc.demo.id
  cidr_block        = "10.48.2.0/24"
  availability_zone = "us-east-1b"

  tags = {
    Name = "tf-ec2_vpc_network-private"
  }
}

resource "aws_internet_gateway" "demo" {
  vpc_id = aws_vpc.demo.id

  tags = {
    Name = "tf-ec2_vpc_network-demo"
  }
}

resource "aws_eip" "nat" {
  domain = "vpc"

  tags = {
    Name = "tf-ec2_vpc_network-nat"
  }
}

# Untagged, as kumo keeps no tags given to CreateNatGateway.
resource "aws_nat_gateway" "demo" {
  allocation_id = aws_eip.nat.id
  subnet_id     = aws_subnet.public.id

  depends_on = [aws_internet_gateway.demo]
}

resource "aws_route_table" "public" {
  vpc_id = aws_vpc.demo.id

  route {
    cidr_block = "0.0.0.0/0"
    gateway_id = aws_internet_gateway.demo.id
  }

  route {
    cidr_block     = "172.16.0.0/12"
    nat_gateway_id = aws_nat_gateway.demo.id
  }

  route {
    cidr_block = "192.168.0.0/16"
    gateway_id = aws_internet_gateway.demo.id
  }

  tags = {
    Name = "tf-ec2_vpc_network-public"
    Step = "update"
  }
}

resource "aws_route_table" "private" {
  vpc_id = aws_vpc.demo.id

  tags = {
    Name = "tf-ec2_vpc_network-private"
  }
}

resource "aws_route" "private_default" {
  route_table_id         = aws_route_table.private.id
  destination_cidr_block = "0.0.0.0/0"
  gateway_id             = aws_internet_gateway.demo.id
}

resource "aws_route_table_association" "public" {
  subnet_id      = aws_subnet.public.id
  route_table_id = aws_route_table.public.id
}

resource "aws_route_table_association" "private" {
  subnet_id      = aws_subnet.private.id
  route_table_id = aws_route_table.public.id
}

resource "aws_main_route_table_association" "demo" {
  vpc_id         = aws_vpc.demo.id
  route_table_id = aws_route_table.private.id
}

# A second VPC whose main route table Terraform adopts.
resource "aws_vpc" "adopted" {
  cidr_block = "10.49.0.0/16"

  tags = {
    Name = "tf-ec2_vpc_network-adopted"
  }
}

resource "aws_default_route_table" "adopted" {
  default_route_table_id = aws_vpc.adopted.default_route_table_id

  tags = {
    Name = "tf-ec2_vpc_network-adopted"
  }
}

data "aws_route_table" "main" {
  vpc_id = aws_vpc.demo.id

  filter {
    name   = "association.main"
    values = ["true"]
  }

  depends_on = [aws_main_route_table_association.demo]

  lifecycle {
    postcondition {
      condition     = self.id == aws_route_table.private.id
      error_message = "expected the private route table to be the main one, got ${self.id}"
    }
  }
}

data "aws_route_table" "of_private_subnet" {
  subnet_id = aws_subnet.private.id

  depends_on = [aws_route_table_association.private]

  lifecycle {
    postcondition {
      condition     = self.id == aws_route_table.public.id
      error_message = "expected the public route table, got ${self.id}"
    }
  }
}
