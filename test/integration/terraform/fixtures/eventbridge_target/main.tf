resource "aws_sqs_queue" "target" {
  name = "tf-eventbridge-target-queue"
}

resource "aws_cloudwatch_event_rule" "demo" {
  name          = "tf-eventbridge-target-rule"
  event_pattern = "{\"source\":[\"kumo.terraform\"]}"

  tags = {
    env = "terraform"
  }
}

resource "aws_cloudwatch_event_target" "demo" {
  rule      = aws_cloudwatch_event_rule.demo.name
  target_id = "tf-eventbridge-target-id"
  arn       = aws_sqs_queue.target.arn
}

resource "aws_sqs_queue" "fifo" {
  name                        = "tf-eventbridge-target-queue.fifo"
  fifo_queue                  = true
  content_based_deduplication = true
}

resource "aws_sqs_queue" "dead_letter" {
  name = "tf-eventbridge-target-dlq"
}

resource "aws_cloudwatch_event_target" "fifo" {
  rule      = aws_cloudwatch_event_rule.demo.name
  target_id = "tf-eventbridge-target-fifo-id"
  arn       = aws_sqs_queue.fifo.arn

  sqs_target {
    message_group_id = "tf-eventbridge-target-group"
  }

  dead_letter_config {
    arn = aws_sqs_queue.dead_letter.arn
  }

  retry_policy {
    maximum_event_age_in_seconds = 3600
    maximum_retry_attempts       = 2
  }
}
