# A group whose instances are replaced by an instance refresh when its launch
# template changes.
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
  instance_type          = "t3.micro"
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
