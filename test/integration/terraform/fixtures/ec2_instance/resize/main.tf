# The unprotect step with the settings that need a stopped instance: the
# instance type and the user data. The provider stops the instance, changes the
# attributes with ModifyInstanceAttribute and starts it again.
data "aws_availability_zones" "available" {
  state = "available"
}

data "aws_ami" "al2023_x86_64" {
  owners = ["amazon"]

  filter {
    name   = "name"
    values = ["al2023-ami-2023.*-x86_64"]
  }
}

data "aws_ami" "al2023_arm64" {
  owners = ["amazon"]

  filter {
    name   = "name"
    values = ["al2023-ami-2023.*-arm64"]
  }
}

resource "aws_vpc" "main" {
  cidr_block = "10.60.0.0/16"

  tags = {
    Name = "tf-ec2_instance-vpc"
  }
}

resource "aws_subnet" "main" {
  vpc_id            = aws_vpc.main.id
  cidr_block        = "10.60.1.0/24"
  availability_zone = data.aws_availability_zones.available.names[0]

  tags = {
    Name = "tf-ec2_instance-subnet"
  }
}

resource "aws_security_group" "main" {
  name        = "tf-ec2_instance-sg"
  description = "tf-ec2_instance"
  vpc_id      = aws_vpc.main.id
}

resource "aws_key_pair" "main" {
  key_name   = "tf-ec2_instance-key"
  public_key = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIId3+mH1jL1r2+39OMkV0NKu6w7N+EM3Lud8VjcWMW8p kumo-test"
}

resource "aws_instance" "full" {
  ami                    = data.aws_ami.al2023_x86_64.id
  instance_type          = "t3.small"
  subnet_id              = aws_subnet.main.id
  vpc_security_group_ids = [aws_security_group.main.id]
  key_name               = aws_key_pair.main.key_name
  private_ip             = "10.60.1.20"

  user_data                            = "#!/bin/sh\necho resize\n"
  disable_api_termination              = false
  disable_api_stop                     = false
  instance_initiated_shutdown_behavior = "stop"
  monitoring                           = false

  credit_specification {
    cpu_credits = "unlimited"
  }

  metadata_options {
    http_tokens                 = "optional"
    http_put_response_hop_limit = 3
    instance_metadata_tags      = "disabled"
  }

  root_block_device {
    volume_size           = 20
    volume_type           = "gp3"
    iops                  = 4000
    throughput            = 250
    delete_on_termination = true

    tags = {
      Name = "tf-ec2_instance-root"
    }
  }

  ebs_block_device {
    device_name           = "/dev/sdf"
    volume_size           = 10
    volume_type           = "gp3"
    delete_on_termination = true

    tags = {
      Name = "tf-ec2_instance-data"
    }
  }

  tags = {
    Name = "tf-ec2_instance-full"
    Step = "resize"
  }
}

resource "aws_instance" "arm" {
  ami           = data.aws_ami.al2023_arm64.id
  instance_type = "t4g.small"

  volume_tags = {
    Name = "tf-ec2_instance-arm-volume"
  }

  tags = {
    Name = "tf-ec2_instance-arm"
  }
}

resource "aws_instance" "cpu" {
  ami           = data.aws_ami.al2023_x86_64.id
  instance_type = "m6i.xlarge"
  subnet_id     = aws_subnet.main.id

  cpu_options {
    core_count       = 2
    threads_per_core = 1
  }

  tags = {
    Name = "tf-ec2_instance-cpu"
  }
}

data "aws_instance" "full" {
  instance_id = aws_instance.full.id

  lifecycle {
    postcondition {
      condition = (
        self.instance_type == "t3.small"
        && self.instance_state == "running"
        && self.tags["Step"] == "resize"
        && one(self.root_block_device).delete_on_termination
      )
      error_message = "the instance is not read back: ${jsonencode(self)}"
    }
  }
}

output "full_instance_type" {
  value = aws_instance.full.instance_type
}
