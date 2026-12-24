# A new version of the launch template, which the provider rolls out with an
# instance refresh.
data "aws_ami" "al2023" {
  owners = ["amazon"]

  filter {
    name   = "name"
    values = ["al2023-ami-2023.*-x86_64"]
  }
}

resource "aws_launch_template" "this" {
  name                   = "tf-autoscaling-instance-refresh"
  image_id               = data.aws_ami.al2023.id
  instance_type          = "t3.small"
  update_default_version = true
}

resource "aws_autoscaling_group" "this" {
  name               = "tf-autoscaling-instance-refresh"
  availability_zones = ["us-east-1a", "us-east-1b"]
  min_size           = 1
  max_size           = 3
  desired_capacity   = 2

  launch_template {
    id      = aws_launch_template.this.id
    version = aws_launch_template.this.latest_version
  }

  instance_refresh {
    strategy = "Rolling"

    preferences {
      min_healthy_percentage = 50
      instance_warmup        = 0
    }
  }
}

# Without hooks or a warmup kumo has replaced the instances by the time the
# apply reads them back.
data "aws_instances" "refreshed" {
  instance_state_names = ["running"]

  filter {
    name   = "tag:aws:autoscaling:groupName"
    values = [aws_autoscaling_group.this.name]
  }

  filter {
    name   = "instance-type"
    values = ["t3.small"]
  }

  depends_on = [aws_autoscaling_group.this]

  lifecycle {
    postcondition {
      condition     = length(self.ids) == 2
      error_message = "The instance refresh did not replace the instances of the group."
    }
  }
}
