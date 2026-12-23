# An Auto Scaling group with its policies, schedule and notification. The
# provider waits for the desired instances to be InService and Healthy, and the
# launch hook holds each one until its 30 second timeout passes.
data "aws_ami" "al2023" {
  owners = ["amazon"]

  filter {
    name   = "name"
    values = ["al2023-ami-2023.*-x86_64"]
  }
}

resource "aws_launch_configuration" "this" {
  name_prefix   = "tf-autoscaling-group-"
  image_id      = data.aws_ami.al2023.id
  instance_type = "t3.micro"

  lifecycle {
    create_before_destroy = true
  }
}

resource "aws_sns_topic" "this" {
  name = "tf-autoscaling-group-events"
}

resource "aws_autoscaling_group" "this" {
  name                 = "tf-autoscaling-group-demo"
  launch_configuration = aws_launch_configuration.this.name
  availability_zones   = ["us-east-1a", "us-east-1b"]
  min_size             = 1
  max_size             = 3
  desired_capacity     = 2

  initial_lifecycle_hook {
    name                 = "tf-autoscaling-group-launch"
    lifecycle_transition = "autoscaling:EC2_INSTANCE_LAUNCHING"
    default_result       = "CONTINUE"
    heartbeat_timeout    = 30
  }

  tag {
    key                 = "Name"
    value               = "tf-autoscaling-group-demo"
    propagate_at_launch = true
  }
}

resource "aws_autoscaling_policy" "out" {
  name                   = "tf-autoscaling-group-out"
  autoscaling_group_name = aws_autoscaling_group.this.name
  adjustment_type        = "ChangeInCapacity"
  scaling_adjustment     = 1
  cooldown               = 120
}

resource "aws_autoscaling_policy" "cpu" {
  name                   = "tf-autoscaling-group-cpu"
  autoscaling_group_name = aws_autoscaling_group.this.name
  policy_type            = "TargetTrackingScaling"

  target_tracking_configuration {
    predefined_metric_specification {
      predefined_metric_type = "ASGAverageCPUUtilization"
    }

    target_value = 50
  }
}

resource "aws_autoscaling_schedule" "night" {
  scheduled_action_name  = "tf-autoscaling-group-night"
  autoscaling_group_name = aws_autoscaling_group.this.name
  min_size               = 0
  max_size               = 1
  desired_capacity       = 0
  recurrence             = "0 20 * * *"
}

resource "aws_autoscaling_notification" "this" {
  group_names = [aws_autoscaling_group.this.name]
  topic_arn   = aws_sns_topic.this.arn

  notifications = [
    "autoscaling:EC2_INSTANCE_LAUNCH",
    "autoscaling:EC2_INSTANCE_TERMINATE",
  ]
}

# The group's instances must be real to EC2, with the group's tags.
data "aws_instances" "members" {
  instance_tags = {
    "aws:autoscaling:groupName" = aws_autoscaling_group.this.name
    "Name"                      = "tf-autoscaling-group-demo"
  }

  lifecycle {
    postcondition {
      condition     = length(self.ids) == 2
      error_message = "expected 2 running instances, got ${jsonencode(self.ids)}"
    }
  }
}
