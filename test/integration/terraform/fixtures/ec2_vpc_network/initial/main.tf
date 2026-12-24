# A VPC with a public and a private subnet, as terraform-aws-modules/vpc lays it
# out. The update step replaces routes and associations and takes over the main
# route table; the destroy at the end needs every delete and disassociation.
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
    cidr_block = "172.16.0.0/12"
    gateway_id = aws_internet_gateway.demo.id
  }

  tags = {
    Name = "tf-ec2_vpc_network-public"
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
  nat_gateway_id         = aws_nat_gateway.demo.id
}

resource "aws_route" "private_extra" {
  route_table_id         = aws_route_table.private.id
  destination_cidr_block = "192.0.2.0/24"
  nat_gateway_id         = aws_nat_gateway.demo.id
}

resource "aws_route_table_association" "public" {
  subnet_id      = aws_subnet.public.id
  route_table_id = aws_route_table.public.id
}

resource "aws_route_table_association" "private" {
  subnet_id      = aws_subnet.private.id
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

  lifecycle {
    postcondition {
      condition     = self.id == aws_vpc.demo.main_route_table_id
      error_message = "expected the main route table of the VPC, got ${self.id}"
    }
  }
}

data "aws_route_table" "of_public_subnet" {
  subnet_id = aws_subnet.public.id

  depends_on = [aws_route_table_association.public]

  lifecycle {
    postcondition {
      condition     = self.id == aws_route_table.public.id
      error_message = "expected the public route table, got ${self.id}"
    }
  }
}
