# IPv6 routes, as their own resources and inline in a route table, and the
# egress-only internet gateway that one of them targets.
resource "aws_vpc" "demo" {
  cidr_block = "10.59.0.0/16"

  tags = {
    Name = "tf-ec2_route_ipv6-demo"
  }
}

resource "aws_internet_gateway" "demo" {
  vpc_id = aws_vpc.demo.id

  tags = {
    Name = "tf-ec2_route_ipv6-demo"
  }
}

resource "aws_egress_only_internet_gateway" "demo" {
  vpc_id = aws_vpc.demo.id

  tags = {
    Name = "tf-ec2_route_ipv6-demo"
  }
}

resource "aws_route_table" "routes" {
  vpc_id = aws_vpc.demo.id

  tags = {
    Name = "tf-ec2_route_ipv6-routes"
  }
}

resource "aws_route" "everywhere" {
  route_table_id              = aws_route_table.routes.id
  destination_ipv6_cidr_block = "::/0"
  gateway_id                  = aws_internet_gateway.demo.id
}

resource "aws_route" "egress_only" {
  route_table_id              = aws_route_table.routes.id
  destination_ipv6_cidr_block = "2001:db8::/64"
  egress_only_gateway_id      = aws_egress_only_internet_gateway.demo.id
}

resource "aws_route_table" "inline" {
  vpc_id = aws_vpc.demo.id

  route {
    ipv6_cidr_block = "::/0"
    gateway_id      = aws_internet_gateway.demo.id
  }

  tags = {
    Name = "tf-ec2_route_ipv6-inline"
  }
}
