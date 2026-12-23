# aws_launch_template and an instance launched from it. The no-changes plan
# after apply checks that DescribeLaunchTemplates and
# DescribeLaunchTemplateVersions return the template data as it was written,
# and that the instance carries the template's tags, which the provider reads
# the launch_template block from. The update step creates a second version,
# makes it the default and replaces the instance with one of that version.
resource "aws_vpc" "main" {
  cidr_block = "10.61.0.0/16"

  tags = {
    Name = "tf-ec2_launch_template-vpc"
  }
}

resource "aws_subnet" "main" {
  vpc_id     = aws_vpc.main.id
  cidr_block = "10.61.1.0/24"

  tags = {
    Name = "tf-ec2_launch_template-subnet"
  }
}

resource "aws_security_group" "main" {
  name        = "tf-ec2_launch_template-sg"
  description = "tf-ec2_launch_template"
  vpc_id      = aws_vpc.main.id
}

resource "aws_launch_template" "web" {
  name                   = "tf-ec2_launch_template-web"
  description            = "create"
  update_default_version = true

  image_id               = "ami-0a1b2c3d4e5f60001"
  instance_type          = "t3.micro"
  key_name               = "tf-ec2_launch_template-key"
  vpc_security_group_ids = [aws_security_group.main.id]

  block_device_mappings {
    device_name = "/dev/xvda"

    ebs {
      volume_size           = 20
      volume_type           = "gp3"
      delete_on_termination = "true"
    }
  }

  metadata_options {
    http_endpoint               = "enabled"
    http_tokens                 = "required"
    http_put_response_hop_limit = 2
  }

  tag_specifications {
    resource_type = "instance"

    tags = {
      Name = "tf-ec2_launch_template-web"
    }
  }

  tags = {
    Env = "test"
  }
}

# A template that nothing launches from, holding settings kumo's instances do
# not model.
resource "aws_launch_template" "full" {
  name = "tf-ec2_launch_template-full"

  image_id                             = "ami-0a1b2c3d4e5f60001"
  instance_type                        = "m6i.large"
  kernel_id                            = "aki-1a2b3c4d"
  ram_disk_id                          = "ari-1a2b3c4d"
  user_data                            = base64encode("#!/bin/sh\necho create\n")
  disable_api_stop                     = true
  disable_api_termination              = true
  instance_initiated_shutdown_behavior = "terminate"
  ebs_optimized                        = "true"

  capacity_reservation_specification {
    capacity_reservation_preference = "open"
  }

  cpu_options {
    core_count       = 1
    threads_per_core = 2
  }

  iam_instance_profile {
    name = "tf-ec2_launch_template-profile"
  }

  instance_market_options {
    market_type = "spot"

    spot_options {
      max_price          = "0.5"
      spot_instance_type = "one-time"
    }
  }

  maintenance_options {
    auto_recovery = "default"
  }

  monitoring {
    enabled = true
  }

  network_interfaces {
    device_index                = 0
    associate_public_ip_address = "false"
    delete_on_termination       = "true"
    security_groups             = [aws_security_group.main.id]
    subnet_id                   = aws_subnet.main.id
  }

  placement {
    tenancy = "default"
  }

  private_dns_name_options {
    enable_resource_name_dns_a_record = true
    hostname_type                     = "ip-name"
  }

  tag_specifications {
    resource_type = "volume"

    tags = {
      Name = "tf-ec2_launch_template-volume"
    }
  }
}

resource "aws_instance" "from_template" {
  subnet_id = aws_subnet.main.id

  launch_template {
    id      = aws_launch_template.web.id
    version = aws_launch_template.web.latest_version
  }

  tags = {
    Name = "tf-ec2_launch_template-web"
  }
}

data "aws_instance" "from_template" {
  instance_id = aws_instance.from_template.id

  lifecycle {
    postcondition {
      condition = (
        self.instance_type == "t3.micro"
        && self.ami == "ami-0a1b2c3d4e5f60001"
        && self.key_name == "tf-ec2_launch_template-key"
        && contains(self.vpc_security_group_ids, aws_security_group.main.id)
        && one(self.root_block_device).volume_size == 20
        && self.metadata_options[0].http_tokens == "required"
      )
      error_message = "the instance does not follow its template: ${jsonencode(self)}"
    }
  }
}

data "aws_launch_template" "web" {
  name       = aws_launch_template.web.name
  depends_on = [aws_instance.from_template]

  lifecycle {
    postcondition {
      condition = (
        self.default_version == 1
        && self.latest_version == 1
        && self.instance_type == "t3.micro"
        && self.tags["Env"] == "test"
      )
      error_message = "the template is not read back: ${jsonencode(self)}"
    }
  }
}

output "latest_version" {
  value = tostring(aws_launch_template.web.latest_version)
}
