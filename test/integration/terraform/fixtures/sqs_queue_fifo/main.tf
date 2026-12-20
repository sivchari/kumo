# A FIFO queue reports the high throughput attributes with their defaults even
# when the configuration names none of them.
resource "aws_sqs_queue" "default" {
  name       = "tf-sqs-queue-fifo-default.fifo"
  fifo_queue = true

  lifecycle {
    postcondition {
      condition = (
        self.content_based_deduplication == false &&
        self.deduplication_scope == "queue" &&
        self.fifo_throughput_limit == "perQueue"
      )
      error_message = "a new FIFO queue must report the documented defaults"
    }
  }
}

resource "aws_sqs_queue" "high_throughput" {
  name                        = "tf-sqs-queue-fifo-high.fifo"
  fifo_queue                  = true
  content_based_deduplication = true
  deduplication_scope         = "messageGroup"
  fifo_throughput_limit       = "perMessageGroupId"

  lifecycle {
    postcondition {
      condition = (
        self.content_based_deduplication == true &&
        self.deduplication_scope == "messageGroup" &&
        self.fifo_throughput_limit == "perMessageGroupId"
      )
      error_message = "the high throughput attributes must read back"
    }
  }
}
