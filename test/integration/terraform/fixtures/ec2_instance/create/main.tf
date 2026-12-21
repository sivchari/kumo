# EC2 instances launched through aws_instance. The create path reads
# DescribeInstanceTypes, and every read calls DescribeInstanceAttribute,
# DescribeVolumes and DescribeInstanceCreditSpecifications, so the no-changes
# plan after apply checks that all of them read back what RunInstances stored.
# The data sources and their postconditions (which fail the plan hard, unlike a
# check block) pin the instance type catalog and what the instance reads back.
# The later steps change the instance in place and check the same round trip
# through ModifyInstanceAttribute and its siblings.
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

# Every setting RunInstances takes that DescribeInstances,
# DescribeInstanceAttribute or DescribeVolumes reports back.
resource "aws_instance" "full" {
  ami                    = data.aws_ami.al2023_x86_64.id
  instance_type          = "t3.micro"
  subnet_id              = aws_subnet.main.id
  vpc_security_group_ids = [aws_security_group.main.id]
  key_name               = aws_key_pair.main.key_name
  private_ip             = "10.60.1.20"

  user_data                            = "#!/bin/sh\necho create\n"
  disable_api_termination              = true
  disable_api_stop                     = true
  instance_initiated_shutdown_behavior = "terminate"
  monitoring                           = true

  credit_specification {
    cpu_credits = "standard"
  }

  metadata_options {
    http_tokens                 = "required"
    http_put_response_hop_limit = 2
    instance_metadata_tags      = "enabled"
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
    Step = "create"
  }
}

# An arm64 instance outside any subnet, with default settings and the tags of
# its volumes set on the instance.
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

# An instance type that is not burstable, with its CPU options changed.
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

data "aws_ec2_instance_type" "t3_micro" {
  instance_type = "t3.micro"

  lifecycle {
    postcondition {
      condition = (
        self.default_vcpus == 2
        && self.default_cores == 1
        && self.default_threads_per_core == 2
        && self.memory_size == 1024
        && self.hypervisor == "nitro"
        && self.burstable_performance_supported
        && self.free_tier_eligible
        && self.current_generation
        && !self.bare_metal
        && self.ebs_optimized_support == "default"
        && self.ebs_performance_baseline_bandwidth == 87
        && self.ebs_performance_maximum_bandwidth == 2085
        && self.maximum_network_interfaces == 2
        && self.maximum_ipv4_addresses_per_interface == 2
        && self.network_performance == "Up to 5 Gigabit"
        && self.ena_support == "required"
        && contains(self.supported_architectures, "x86_64")
        && contains(self.supported_usages_classes, "spot")
        && contains(self.supported_virtualization_types, "hvm")
        && contains(self.valid_threads_per_core, 1)
        && contains(self.valid_threads_per_core, 2)
      )
      error_message = "unexpected instance type read-back: ${jsonencode(self)}"
    }
  }
}

data "aws_ec2_instance_types" "arm_burstable" {
  filter {
    name   = "processor-info.supported-architecture"
    values = ["arm64"]
  }

  filter {
    name   = "burstable-performance-supported"
    values = ["true"]
  }

  lifecycle {
    postcondition {
      condition     = length(self.instance_types) == 7 && alltrue([for t in self.instance_types : startswith(t, "t4g.")])
      error_message = "expected the seven t4g sizes, got ${jsonencode(self.instance_types)}"
    }
  }
}

data "aws_ec2_instance_types" "xen" {
  filter {
    name   = "hypervisor"
    values = ["xen"]
  }

  lifecycle {
    postcondition {
      condition     = length(self.instance_types) == 7 && alltrue([for t in self.instance_types : startswith(t, "t2.")])
      error_message = "expected the seven t2 sizes, got ${jsonencode(self.instance_types)}"
    }
  }
}

# The data source reads the same attributes the resource does.
data "aws_instance" "full" {
  instance_id = aws_instance.full.id

  lifecycle {
    postcondition {
      condition = (
        self.instance_type == "t3.micro"
        && self.subnet_id == aws_subnet.main.id
        && self.private_ip == "10.60.1.20"
        && self.key_name == aws_key_pair.main.key_name
        && self.disable_api_termination
        && self.monitoring
        && self.tags["Step"] == "create"
        && one(self.root_block_device).volume_size == 20
        && one(self.root_block_device).volume_type == "gp3"
        && one(self.root_block_device).iops == 4000
        && one(self.root_block_device).throughput == 250
        && one(self.root_block_device).delete_on_termination
        && length(self.ebs_block_device) == 1
        && one(self.ebs_block_device).device_name == "/dev/sdf"
        && one(self.ebs_block_device).volume_size == 10
        && self.metadata_options[0].http_tokens == "required"
        && self.metadata_options[0].http_put_response_hop_limit == 2
        && contains(self.vpc_security_group_ids, aws_security_group.main.id)
      )
      error_message = "the instance is not read back: ${jsonencode(self)}"
    }
  }
}

output "full_instance_type" {
  value = aws_instance.full.instance_type
}

output "full_root_volume_size" {
  value = tostring(aws_instance.full.root_block_device[0].volume_size)
}

output "arm_instance_type" {
  value = aws_instance.arm.instance_type
}

output "cpu_threads_per_core" {
  value = tostring(aws_instance.cpu.cpu_options[0].threads_per_core)
}
