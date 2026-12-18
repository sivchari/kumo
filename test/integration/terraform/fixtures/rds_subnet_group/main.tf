resource "aws_vpc" "demo" {
  cidr_block = "10.44.0.0/16"

  tags = {
    Name = "tf-rds_subnet_group-vpc"
  }
}

resource "aws_subnet" "a" {
  vpc_id            = aws_vpc.demo.id
  cidr_block        = "10.44.1.0/24"
  availability_zone = "us-east-1a"

  tags = {
    Name = "tf-rds_subnet_group-a"
  }
}

resource "aws_subnet" "b" {
  vpc_id            = aws_vpc.demo.id
  cidr_block        = "10.44.2.0/24"
  availability_zone = "us-east-1b"

  tags = {
    Name = "tf-rds_subnet_group-b"
  }
}

resource "aws_db_subnet_group" "demo" {
  name        = "tf-rds_subnet_group-demo"
  description = "kumo terraform e2e"
  subnet_ids  = [aws_subnet.a.id, aws_subnet.b.id]

  tags = {
    env         = "terraform"
    cost-center = "100"
  }
}

# Read the group back through the data source and fail the plan hard if the
# subnets, VPC or status that kumo reports do not match what was created.
data "aws_db_subnet_group" "demo" {
  name = aws_db_subnet_group.demo.name

  lifecycle {
    postcondition {
      condition     = self.vpc_id == aws_vpc.demo.id
      error_message = "expected vpc_id ${aws_vpc.demo.id}, got ${self.vpc_id}"
    }

    postcondition {
      condition     = toset(self.subnet_ids) == toset([aws_subnet.a.id, aws_subnet.b.id])
      error_message = "expected both subnets in the group, got ${jsonencode(self.subnet_ids)}"
    }

    postcondition {
      condition     = self.status == "Complete"
      error_message = "expected status Complete, got ${self.status}"
    }
  }
}
