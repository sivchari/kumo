resource "aws_sqs_queue" "target" {
  name = "tf-scheduler-schedule-target"
}

resource "aws_scheduler_schedule_group" "this" {
  name = "tf-scheduler-schedule-group"

  tags = {
    env  = "test"
    team = "a"
  }
}

resource "aws_scheduler_schedule" "this" {
  name                = "tf-scheduler-schedule-demo"
  group_name          = aws_scheduler_schedule_group.this.name
  schedule_expression = "rate(1 hour)"
  description         = "first"

  # In UTC: the provider reads the dates back in UTC.
  start_date = "2030-01-01T01:00:00Z"
  end_date   = "2030-02-01T01:00:00Z"

  flexible_time_window {
    mode = "OFF"
  }

  target {
    arn      = aws_sqs_queue.target.arn
    role_arn = "arn:aws:iam::000000000000:role/tf-scheduler-schedule-role"
    input    = jsonencode({ message = "hello" })

    retry_policy {
      maximum_event_age_in_seconds = 3600
      maximum_retry_attempts       = 3
    }
  }
}
