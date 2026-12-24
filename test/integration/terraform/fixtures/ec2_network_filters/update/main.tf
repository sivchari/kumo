# The public tier and its route table move from subnet a to subnet b, so the
# filtered reads change with the tags and the association.
resource "aws_vpc" "demo" {
  cidr_block = "10.44.0.0/16"

  tags = {
    Name = "tf-ec2_network_filters-demo"
  }
}

resource "aws_vpc" "other" {
  cidr_block = "10.45.0.0/16"

  tags = {
    Name = "tf-ec2_network_filters-other"
  }
}

resource "aws_subnet" "a" {
  vpc_id            = aws_vpc.demo.id
  cidr_block        = "10.44.1.0/24"
  availability_zone = "us-east-1a"

  tags = {
    Name = "tf-ec2_network_filters-a"
    Tier = "private"
  }
}

resource "aws_subnet" "b" {
  vpc_id            = aws_vpc.demo.id
  cidr_block        = "10.44.2.0/24"
  availability_zone = "us-east-1b"

  tags = {
    Name = "tf-ec2_network_filters-b"
    Tier = "public"
  }
}

resource "aws_subnet" "other" {
  vpc_id            = aws_vpc.other.id
  cidr_block        = "10.45.1.0/24"
  availability_zone = "us-east-1a"

  tags = {
    Name = "tf-ec2_network_filters-other"
    Tier = "public"
  }
}

resource "aws_internet_gateway" "demo" {
  vpc_id = aws_vpc.demo.id

  tags = {
    Name = "tf-ec2_network_filters-demo"
  }
}

resource "aws_internet_gateway" "other" {
  vpc_id = aws_vpc.other.id

  tags = {
    Name = "tf-ec2_network_filters-other"
  }
}

resource "aws_route_table" "public" {
  vpc_id = aws_vpc.demo.id

  route {
    cidr_block = "0.0.0.0/0"
    gateway_id = aws_internet_gateway.demo.id
  }

  tags = {
    Name = "tf-ec2_network_filters-public"
  }
}

resource "aws_route_table" "private" {
  vpc_id = aws_vpc.demo.id

  tags = {
    Name = "tf-ec2_network_filters-private"
  }
}

resource "aws_route_table_association" "public" {
  subnet_id      = aws_subnet.b.id
  route_table_id = aws_route_table.public.id
}

resource "aws_nat_gateway" "demo" {
  connectivity_type = "private"
  subnet_id         = aws_subnet.a.id

  tags = {
    Name = "tf-ec2_network_filters-demo"
  }
}

resource "aws_security_group" "web" {
  name   = "tf-ec2_network_filters-web"
  vpc_id = aws_vpc.demo.id

  ingress {
    from_port   = 443
    to_port     = 443
    protocol    = "tcp"
    cidr_blocks = ["10.44.0.0/16"]
  }
}

resource "aws_security_group" "db" {
  name   = "tf-ec2_network_filters-db"
  vpc_id = aws_vpc.demo.id

  ingress {
    from_port       = 5432
    to_port         = 5432
    protocol        = "tcp"
    security_groups = [aws_security_group.web.id]
  }
}

resource "aws_key_pair" "demo" {
  key_name   = "tf-ec2_network_filters-demo"
  public_key = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIId3+mH1jL1r2+39OMkV0NKu6w7N+EM3Lud8VjcWMW8p kumo-test"

  tags = {
    Name = "tf-ec2_network_filters-demo"
  }
}

data "aws_subnets" "public" {
  filter {
    name   = "vpc-id"
    values = [aws_vpc.demo.id]
  }

  tags = {
    Tier = "public"
  }

  depends_on = [aws_subnet.a, aws_subnet.b, aws_subnet.other]

  lifecycle {
    postcondition {
      condition     = length(self.ids) == 1 && contains(self.ids, aws_subnet.b.id)
      error_message = "expected subnet b only, got ${jsonencode(self.ids)}"
    }
  }
}

data "aws_route_table" "by_subnet" {
  subnet_id = aws_subnet.b.id

  depends_on = [aws_route_table_association.public, aws_route_table.private]

  lifecycle {
    postcondition {
      condition     = self.id == aws_route_table.public.id
      error_message = "expected the public route table, got ${self.id}"
    }
  }
}
