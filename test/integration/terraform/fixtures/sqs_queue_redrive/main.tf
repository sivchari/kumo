resource "aws_sqs_queue" "dead_letter" {
  name = "tf-sqs-queue-redrive-dlq"
}

resource "aws_sqs_queue" "source" {
  name = "tf-sqs-queue-redrive-source"

  redrive_policy = jsonencode({
    deadLetterTargetArn = aws_sqs_queue.dead_letter.arn
    maxReceiveCount     = 5
  })

  lifecycle {
    postcondition {
      condition     = jsondecode(self.redrive_policy).maxReceiveCount == 5
      error_message = "the redrive policy must read back with its count as a number"
    }
  }
}
