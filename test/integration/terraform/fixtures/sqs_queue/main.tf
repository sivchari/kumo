resource "aws_sqs_queue" "demo" {
  name                       = "tf-sqs-queue-demo"
  visibility_timeout_seconds = 45

  tags = {
    env = "terraform"
  }

  lifecycle {
    postcondition {
      condition     = self.sqs_managed_sse_enabled == true
      error_message = "a new queue must report SSE-SQS as enabled"
    }
  }
}
