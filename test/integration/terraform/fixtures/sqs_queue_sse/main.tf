# A queue that names no encryption attribute is on SSE-SQS, and a plan after
# apply stays empty only when the read-back matches what the provider stored.
resource "aws_sqs_queue" "default" {
  name                       = "tf-sqs-queue-sse-default"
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

resource "aws_sqs_queue" "unencrypted" {
  name                    = "tf-sqs-queue-sse-unencrypted"
  sqs_managed_sse_enabled = false

  lifecycle {
    postcondition {
      condition     = self.sqs_managed_sse_enabled == false
      error_message = "a queue created with SSE-SQS disabled must report it as disabled"
    }
  }
}

resource "aws_sqs_queue" "kms" {
  name                              = "tf-sqs-queue-sse-kms"
  kms_master_key_id                 = "alias/aws/sqs"
  kms_data_key_reuse_period_seconds = 600

  lifecycle {
    postcondition {
      condition     = self.kms_master_key_id == "alias/aws/sqs" && self.kms_data_key_reuse_period_seconds == 600
      error_message = "the KMS key and its data key reuse period must read back"
    }
  }
}

resource "aws_sqs_queue" "kms_default_reuse" {
  name              = "tf-sqs-queue-sse-kms-default"
  kms_master_key_id = "alias/aws/sqs"

  lifecycle {
    postcondition {
      condition     = self.kms_data_key_reuse_period_seconds == 300
      error_message = "a queue on a KMS key must report the default data key reuse period"
    }
  }
}
