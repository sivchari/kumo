# Data sources that find network resources through the filters of the EC2
# Describe operations. Every postcondition fails the apply if kumo returns a
# resource the filters exclude, including those other fixtures run against the
# same server.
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
    Tier = "public"
  }
}

resource "aws_subnet" "b" {
  vpc_id            = aws_vpc.demo.id
  cidr_block        = "10.44.2.0/24"
  availability_zone = "us-east-1b"

  tags = {
    Name = "tf-ec2_network_filters-b"
    Tier = "private"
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

# The provider reads an association back by
# association.route-table-association-id.
resource "aws_route_table_association" "public" {
  subnet_id      = aws_subnet.a.id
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

data "aws_vpc" "by_cidr" {
  cidr_block = "10.44.0.0/16"

  filter {
    name   = "tag:Name"
    values = ["tf-ec2_network_filters-*"]
  }

  depends_on = [aws_vpc.demo, aws_vpc.other]

  lifecycle {
    postcondition {
      condition     = self.id == aws_vpc.demo.id
      error_message = "expected the demo VPC, got ${self.id}"
    }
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
      condition     = length(self.ids) == 1 && contains(self.ids, aws_subnet.a.id)
      error_message = "expected subnet a only, got ${jsonencode(self.ids)}"
    }
  }
}

data "aws_subnet" "by_zone" {
  vpc_id            = aws_vpc.demo.id
  availability_zone = "us-east-1b"

  depends_on = [aws_subnet.a, aws_subnet.b]

  lifecycle {
    postcondition {
      condition     = self.id == aws_subnet.b.id
      error_message = "expected subnet b, got ${self.id}"
    }
  }
}

data "aws_internet_gateway" "attached" {
  filter {
    name   = "attachment.vpc-id"
    values = [aws_vpc.demo.id]
  }

  depends_on = [aws_internet_gateway.demo, aws_internet_gateway.other]

  lifecycle {
    postcondition {
      condition     = self.id == aws_internet_gateway.demo.id
      error_message = "expected the demo internet gateway, got ${self.id}"
    }
  }
}

data "aws_route_table" "by_subnet" {
  subnet_id = aws_subnet.a.id

  depends_on = [aws_route_table_association.public, aws_route_table.private]

  lifecycle {
    postcondition {
      condition     = self.id == aws_route_table.public.id
      error_message = "expected the public route table, got ${self.id}"
    }
  }
}

data "aws_route_table" "main" {
  vpc_id = aws_vpc.demo.id

  filter {
    name   = "association.main"
    values = ["true"]
  }

  depends_on = [aws_route_table.public, aws_route_table.private]

  lifecycle {
    postcondition {
      condition     = self.id == aws_vpc.demo.main_route_table_id
      error_message = "expected the main route table, got ${self.id}"
    }
  }
}

data "aws_route_tables" "demo" {
  vpc_id = aws_vpc.demo.id

  depends_on = [aws_route_table.public, aws_route_table.private]

  lifecycle {
    postcondition {
      condition     = toset(self.ids) == toset([aws_vpc.demo.main_route_table_id, aws_route_table.public.id, aws_route_table.private.id])
      error_message = "expected the three route tables of the VPC, got ${jsonencode(self.ids)}"
    }
  }
}

data "aws_nat_gateway" "demo" {
  vpc_id = aws_vpc.demo.id
  state  = "available"

  depends_on = [aws_nat_gateway.demo]

  lifecycle {
    postcondition {
      condition     = self.id == aws_nat_gateway.demo.id
      error_message = "expected the demo NAT gateway, got ${self.id}"
    }
  }
}

data "aws_nat_gateway" "by_tags" {
  tags = {
    Name = "tf-ec2_network_filters-demo"
  }

  depends_on = [aws_nat_gateway.demo]

  lifecycle {
    postcondition {
      condition     = self.id == aws_nat_gateway.demo.id
      error_message = "expected the demo NAT gateway, got ${self.id}"
    }
  }
}

data "aws_security_groups" "https" {
  filter {
    name   = "vpc-id"
    values = [aws_vpc.demo.id]
  }

  filter {
    name   = "ip-permission.from-port"
    values = ["443"]
  }

  depends_on = [aws_security_group.web, aws_security_group.db]

  lifecycle {
    postcondition {
      condition     = length(self.ids) == 1 && contains(self.ids, aws_security_group.web.id)
      error_message = "expected the web group only, got ${jsonencode(self.ids)}"
    }
  }
}

data "aws_security_groups" "open_to_web" {
  filter {
    name   = "ip-permission.group-id"
    values = [aws_security_group.web.id]
  }

  depends_on = [aws_security_group.db]

  lifecycle {
    postcondition {
      condition     = length(self.ids) == 1 && contains(self.ids, aws_security_group.db.id)
      error_message = "expected the db group only, got ${jsonencode(self.ids)}"
    }
  }
}

data "aws_key_pair" "by_tag" {
  filter {
    name   = "tag:Name"
    values = ["tf-ec2_network_filters-*"]
  }

  depends_on = [aws_key_pair.demo]

  lifecycle {
    postcondition {
      condition     = self.key_pair_id == aws_key_pair.demo.key_pair_id
      error_message = "expected the demo key pair, got ${self.id}"
    }
  }
}
