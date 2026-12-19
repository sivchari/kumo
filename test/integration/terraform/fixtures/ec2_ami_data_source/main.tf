# AMI lookup. Most configurations resolve an image with data "aws_ami" before
# creating an instance, so a missing or inexact DescribeImages fails the plan.
# kumo reports a fixed catalog of Amazon Linux and Ubuntu images; the
# postconditions fail the plan hard (a check block would only warn) and pin the
# attributes the provider reads back.
data "aws_ami" "al2023_x86_64" {
  owners = ["amazon"]

  filter {
    name   = "name"
    values = ["al2023-ami-2023.*-x86_64"]
  }

  filter {
    name   = "architecture"
    values = ["x86_64"]
  }

  filter {
    name   = "virtualization-type"
    values = ["hvm"]
  }

  filter {
    name   = "root-device-type"
    values = ["ebs"]
  }

  lifecycle {
    postcondition {
      condition = (
        startswith(self.id, "ami-")
        && self.architecture == "x86_64"
        && self.owner_id == "137112412989"
        && self.image_owner_alias == "amazon"
        && self.state == "available"
        && self.root_device_type == "ebs"
        && self.root_device_name == "/dev/xvda"
        && self.virtualization_type == "hvm"
        && self.public
        && startswith(self.root_snapshot_id, "snap-")
        && length(self.block_device_mappings) == 1
      )
      error_message = "unexpected AMI read-back: ${jsonencode(self)}"
    }
  }
}

data "aws_ami" "al2023_arm64" {
  owners = ["amazon"]

  filter {
    name   = "name"
    values = ["al2023-ami-2023.*-arm64"]
  }

  lifecycle {
    postcondition {
      condition     = self.architecture == "arm64" && self.id != data.aws_ami.al2023_x86_64.id
      error_message = "expected a distinct arm64 image, got ${jsonencode(self)}"
    }
  }
}

# Two Ubuntu releases match the name pattern; most_recent picks the newer one.
data "aws_ami" "ubuntu" {
  most_recent = true
  owners      = ["099720109477"]

  filter {
    name   = "name"
    values = ["ubuntu/images/hvm-ssd*/ubuntu-*-amd64-server-*"]
  }

  filter {
    name   = "state"
    values = ["available"]
  }

  lifecycle {
    postcondition {
      condition     = strcontains(self.name, "ubuntu-noble-24.04") && self.owner_id == "099720109477"
      error_message = "most_recent should pick Ubuntu 24.04, got ${self.name}"
    }
  }
}

output "al2023_x86_64_id" {
  value = data.aws_ami.al2023_x86_64.id
}

output "al2023_arm64_id" {
  value = data.aws_ami.al2023_arm64.id
}

output "ubuntu_latest_id" {
  value = data.aws_ami.ubuntu.id
}
