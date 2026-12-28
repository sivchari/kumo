resource "aws_vpc" "demo" {
  cidr_block = "10.64.0.0/16"

  tags = {
    Name = "tf-ec2_vpc_cidr_association-demo"
  }
}

resource "aws_vpc_ipv4_cidr_block_association" "secondary" {
  vpc_id     = aws_vpc.demo.id
  cidr_block = "10.65.0.0/16"
}

# The subnet lies in the secondary block. Taking the VPC ID from the association
# orders the subnet after it, and destroys the subnet first.
resource "aws_subnet" "secondary" {
  vpc_id     = aws_vpc_ipv4_cidr_block_association.secondary.vpc_id
  cidr_block = "10.65.1.0/24"

  tags = {
    Name = "tf-ec2_vpc_cidr_association-secondary"
  }
}

# A route table created beside a secondary block holds a local route to it,
# which must not show as a change.
resource "aws_route_table" "demo" {
  vpc_id = aws_vpc_ipv4_cidr_block_association.secondary.vpc_id

  tags = {
    Name = "tf-ec2_vpc_cidr_association-demo"
  }
}

data "aws_vpc" "demo" {
  id = aws_vpc_ipv4_cidr_block_association.secondary.vpc_id

  lifecycle {
    postcondition {
      condition = toset([
        for a in self.cidr_block_associations : a.cidr_block if a.state == "associated"
      ]) == toset(["10.64.0.0/16", "10.65.0.0/16"])
      error_message = "both CIDR blocks must read back as associated"
    }
  }
}
