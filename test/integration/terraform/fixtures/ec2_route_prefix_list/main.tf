# Routes to prefix lists, as their own resource and inline in a route table.
# kumo does not emulate the prefix lists that customers manage, so the ID is a
# literal.
resource "aws_vpc" "demo" {
  cidr_block = "10.198.0.0/16"

  tags = {
    Name = "tf-ec2_route_prefix_list-demo"
  }
}

resource "aws_internet_gateway" "demo" {
  vpc_id = aws_vpc.demo.id

  tags = {
    Name = "tf-ec2_route_prefix_list-demo"
  }
}

resource "aws_route_table" "routes" {
  vpc_id = aws_vpc.demo.id

  tags = {
    Name = "tf-ec2_route_prefix_list-routes"
  }
}

resource "aws_route" "prefix_list" {
  route_table_id             = aws_route_table.routes.id
  destination_prefix_list_id = "pl-0123456789abcdef0"
  gateway_id                 = aws_internet_gateway.demo.id
}

resource "aws_route_table" "inline" {
  vpc_id = aws_vpc.demo.id

  route {
    destination_prefix_list_id = "pl-0123456789abcdef0"
    gateway_id                 = aws_internet_gateway.demo.id
  }

  tags = {
    Name = "tf-ec2_route_prefix_list-inline"
  }
}
