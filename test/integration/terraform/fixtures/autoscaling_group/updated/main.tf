# The same group after a new launch configuration, a resize, changed tags,
# processes, metrics, a warm pool, policy and schedule.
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
  instance_type = "t3.small"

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
  max_size             = 4
  desired_capacity     = 3
  termination_policies = ["OldestInstance"]
  suspended_processes  = ["AlarmNotification"]
  enabled_metrics      = ["GroupDesiredCapacity", "GroupInServiceInstances"]

  warm_pool {
    pool_state                  = "Stopped"
    max_group_prepared_capacity = 4
  }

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

  tag {
    key                 = "Owner"
    value               = "kumo"
    propagate_at_launch = false
  }
}

resource "aws_autoscaling_policy" "out" {
  name                   = "tf-autoscaling-group-out"
  autoscaling_group_name = aws_autoscaling_group.this.name
  adjustment_type        = "ChangeInCapacity"
  scaling_adjustment     = 2
  cooldown               = 60
}

resource "aws_autoscaling_policy" "cpu" {
  name                   = "tf-autoscaling-group-cpu"
  autoscaling_group_name = aws_autoscaling_group.this.name
  policy_type            = "TargetTrackingScaling"

  target_tracking_configuration {
    predefined_metric_specification {
      predefined_metric_type = "ASGAverageCPUUtilization"
    }

    target_value = 70
  }
}

resource "aws_autoscaling_schedule" "night" {
  scheduled_action_name  = "tf-autoscaling-group-night"
  autoscaling_group_name = aws_autoscaling_group.this.name
  min_size               = 1
  max_size               = 2
  desired_capacity       = 1
  recurrence             = "0 22 * * *"
  time_zone              = "Asia/Tokyo"
}

resource "aws_autoscaling_notification" "this" {
  group_names = [aws_autoscaling_group.this.name]
  topic_arn   = aws_sns_topic.this.arn

  notifications = [
    "autoscaling:EC2_INSTANCE_LAUNCH",
  ]
}

data "aws_autoscaling_group" "this" {
  name = aws_autoscaling_group.this.name

  lifecycle {
    postcondition {
      condition     = self.desired_capacity == 3 && self.launch_configuration == aws_launch_configuration.this.name
      error_message = "unexpected group read-back: ${jsonencode(self)}"
    }
  }
}
