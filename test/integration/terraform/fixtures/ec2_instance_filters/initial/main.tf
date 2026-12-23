# data "aws_instances" selects instances through DescribeInstances filters. The
# postconditions fail the apply if kumo returns an instance the filters exclude,
# including the instances other fixtures run against the same server.
data "aws_ami" "al2023" {
  owners = ["amazon"]

  filter {
    name   = "name"
    values = ["al2023-ami-2023.*-x86_64"]
  }
}

resource "aws_instance" "web" {
  ami           = data.aws_ami.al2023.id
  instance_type = "t3.micro"

  tags = {
    Name = "tf-ec2_instance_filters-web"
    Role = "web"
  }
}

resource "aws_instance" "db" {
  ami           = data.aws_ami.al2023.id
  instance_type = "t3.small"

  tags = {
    Name  = "tf-ec2_instance_filters-db"
    Role  = "db"
    Extra = "one"
  }
}

data "aws_instances" "by_tag" {
  instance_tags = {
    Name = "tf-ec2_instance_filters-*"
    Role = "web"
  }

  depends_on = [aws_instance.web, aws_instance.db]

  lifecycle {
    postcondition {
      condition     = length(self.ids) == 1 && contains(self.ids, aws_instance.web.id)
      error_message = "expected the web instance only, got ${jsonencode(self.ids)}"
    }
  }
}

data "aws_instances" "by_filters" {
  instance_state_names = ["running"]

  filter {
    name   = "tag:Name"
    values = ["tf-ec2_instance_filters-*"]
  }

  filter {
    name   = "instance-type"
    values = ["t3.small", "m5.large"]
  }

  depends_on = [aws_instance.web, aws_instance.db]

  lifecycle {
    postcondition {
      condition     = length(self.ids) == 1 && contains(self.ids, aws_instance.db.id)
      error_message = "expected the db instance only, got ${jsonencode(self.ids)}"
    }
  }
}

data "aws_instances" "by_tag_key" {
  filter {
    name   = "tag:Name"
    values = ["tf-ec2_instance_filters-*"]
  }

  filter {
    name   = "tag-key"
    values = ["Extra"]
  }

  depends_on = [aws_instance.web, aws_instance.db]

  lifecycle {
    postcondition {
      condition     = length(self.ids) == 1 && contains(self.ids, aws_instance.db.id)
      error_message = "expected the tagged instance only, got ${jsonencode(self.ids)}"
    }
  }
}
