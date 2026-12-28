resource "aws_sqs_queue" "target" {
  name = "tf-scheduler-schedule-target"
}

resource "aws_scheduler_schedule_group" "this" {
  name = "tf-scheduler-schedule-group"

  # One tag changed, one removed and one added.
  tags = {
    env   = "staging"
    owner = "b"
  }
}

# No description: the update has to clear the one that was set.
resource "aws_scheduler_schedule" "this" {
  name                = "tf-scheduler-schedule-demo"
  group_name          = aws_scheduler_schedule_group.this.name
  schedule_expression = "rate(2 hours)"
  state               = "DISABLED"

  # In UTC: the provider reads the dates back in UTC.
  start_date = "2030-01-01T01:00:00Z"
  end_date   = "2030-03-01T01:00:00Z"

  flexible_time_window {
    mode = "OFF"
  }

  target {
    arn      = aws_sqs_queue.target.arn
    role_arn = "arn:aws:iam::000000000000:role/tf-scheduler-schedule-role"
    input    = jsonencode({ message = "bye" })

    retry_policy {
      maximum_event_age_in_seconds = 7200
      maximum_retry_attempts       = 5
    }
  }
}
