# Auto Scaling groups of a launch template: one following the version Terraform
# names, one following $Default, and one with a mixed instances policy.
data "aws_ami" "al2023" {
  owners = ["amazon"]

  filter {
    name   = "name"
    values = ["al2023-ami-2023.*-x86_64"]
  }
}

resource "aws_launch_template" "this" {
  name                   = "tf-autoscaling-launch-template-web"
  image_id               = data.aws_ami.al2023.id
  instance_type          = "t3.micro"
  user_data              = base64encode("#!/bin/sh\necho web\n")
  update_default_version = true

  tag_specifications {
    resource_type = "instance"

    tags = {
      Team = "platform"
    }
  }
}

resource "aws_autoscaling_group" "latest" {
  name               = "tf-autoscaling-launch-template-latest"
  availability_zones = ["us-east-1a", "us-east-1b"]
  min_size           = 1
  max_size           = 3
  desired_capacity   = 2

  launch_template {
    id      = aws_launch_template.this.id
    version = aws_launch_template.this.latest_version
  }

  tag {
    key                 = "Name"
    value               = "tf-autoscaling-launch-template-latest"
    propagate_at_launch = true
  }

  lifecycle {
    postcondition {
      condition     = self.launch_template[0].name == "tf-autoscaling-launch-template-web"
      error_message = "The group does not report the name of its launch template."
    }
  }
}

resource "aws_autoscaling_group" "default" {
  name               = "tf-autoscaling-launch-template-default"
  availability_zones = ["us-east-1a"]
  min_size           = 0
  max_size           = 2
  desired_capacity   = 1

  launch_template {
    name    = aws_launch_template.this.name
    version = "$Default"
  }
}

resource "aws_autoscaling_group" "mixed" {
  name               = "tf-autoscaling-launch-template-mixed"
  availability_zones = ["us-east-1a"]
  min_size           = 0
  max_size           = 6
  desired_capacity   = 4

  mixed_instances_policy {
    instances_distribution {
      on_demand_base_capacity                  = 1
      on_demand_percentage_above_base_capacity = 50
      spot_allocation_strategy                 = "capacity-optimized"
    }

    launch_template {
      launch_template_specification {
        launch_template_id = aws_launch_template.this.id
        version            = aws_launch_template.this.latest_version
      }

      override {
        instance_type = "t3.small"
      }

      override {
        instance_type = "t3.medium"
      }
    }
  }
}
