# An EBS volume, a snapshot of it, and a volume restored from the snapshot. The
# no-changes plan after apply checks that DescribeVolumes and DescribeSnapshots
# read back the size, type, IOPS, throughput and tags faithfully.
#
# aws_volume_attachment is not covered here: it needs an aws_instance, whose
# create path reads DescribeInstanceTypes and the instance attributes, which
# kumo does not serve. The attachment is covered by the SDK integration tests.
data "aws_availability_zones" "available" {
  state = "available"
}

resource "aws_ebs_volume" "data" {
  availability_zone = data.aws_availability_zones.available.names[0]
  size              = 8
  type              = "gp3"

  tags = {
    Name = "tf-ec2-ebs-volume-data"
  }
}

resource "aws_ebs_volume" "provisioned" {
  availability_zone = data.aws_availability_zones.available.names[0]
  size              = 16
  type              = "io2"
  iops              = 2000
  encrypted         = true

  tags = {
    Name = "tf-ec2-ebs-volume-provisioned"
  }
}

resource "aws_ebs_snapshot" "data" {
  volume_id   = aws_ebs_volume.data.id
  description = "tf-ec2-ebs-volume-snapshot"

  tags = {
    Name = "tf-ec2-ebs-volume-snapshot"
  }
}

resource "aws_ebs_volume" "restored" {
  availability_zone = data.aws_availability_zones.available.names[1]
  snapshot_id       = aws_ebs_snapshot.data.id

  tags = {
    Name = "tf-ec2-ebs-volume-restored"
  }
}

data "aws_ebs_volume" "data" {
  most_recent = true

  filter {
    name   = "volume-id"
    values = [aws_ebs_volume.data.id]
  }

  filter {
    name   = "tag:Name"
    values = ["tf-ec2-ebs-volume-data"]
  }

  lifecycle {
    postcondition {
      condition     = self.id == aws_ebs_volume.data.id && self.size == 8 && self.volume_type == "gp3" && self.throughput == 125
      error_message = "the volume is not read back: ${jsonencode(self)}"
    }
  }
}

data "aws_ebs_snapshot" "data" {
  most_recent = true
  owners      = ["self"]

  filter {
    name   = "snapshot-id"
    values = [aws_ebs_snapshot.data.id]
  }

  lifecycle {
    postcondition {
      condition     = self.volume_id == aws_ebs_volume.data.id && self.volume_size == 8 && self.state == "completed"
      error_message = "the snapshot is not read back: ${jsonencode(self)}"
    }
  }
}

output "restored_size" {
  value = tostring(aws_ebs_volume.restored.size)
}
