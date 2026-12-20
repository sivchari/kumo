# An Elastic IP address allocated on its own and one associated with a network
# interface. The no-changes plan after apply checks that DescribeAddresses
# reads back the tags, the association and the private address faithfully. The
# postcondition fails hard if the association is not visible on the address.
resource "aws_vpc" "demo" {
  cidr_block = "10.44.0.0/16"

  tags = {
    Name = "tf-ec2-eip-vpc"
  }
}

resource "aws_subnet" "demo" {
  vpc_id     = aws_vpc.demo.id
  cidr_block = "10.44.1.0/24"

  tags = {
    Name = "tf-ec2-eip-subnet"
  }
}

resource "aws_network_interface" "demo" {
  subnet_id   = aws_subnet.demo.id
  description = "tf-ec2-eip-interface"
  private_ips = ["10.44.1.10"]

  tags = {
    Name = "tf-ec2-eip-interface"
  }
}

resource "aws_eip" "standalone" {
  domain = "vpc"

  tags = {
    Name = "tf-ec2-eip-standalone"
  }
}

resource "aws_eip" "attached" {
  domain = "vpc"

  tags = {
    Name = "tf-ec2-eip-attached"
  }
}

resource "aws_eip_association" "demo" {
  allocation_id        = aws_eip.attached.id
  network_interface_id = aws_network_interface.demo.id
}

data "aws_eip" "attached" {
  id = aws_eip.attached.id

  depends_on = [aws_eip_association.demo]

  lifecycle {
    postcondition {
      condition     = self.network_interface_id == aws_network_interface.demo.id && self.association_id == aws_eip_association.demo.id
      error_message = "the association is not read back: ${jsonencode(self)}"
    }
  }
}

output "standalone_domain" {
  value = aws_eip.standalone.domain
}
