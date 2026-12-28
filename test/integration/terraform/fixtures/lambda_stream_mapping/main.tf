# Event source mappings of a Kinesis stream and an SQS queue with the settings
# that shape their processing. The plan after apply must be empty, so every
# setting has to be read back.
data "aws_iam_policy_document" "assume" {
  statement {
    actions = ["sts:AssumeRole"]

    principals {
      type        = "Service"
      identifiers = ["lambda.amazonaws.com"]
    }
  }
}

resource "aws_iam_role" "demo" {
  name               = "tf-lambda-stream-mapping-demo"
  assume_role_policy = data.aws_iam_policy_document.assume.json
}

data "archive_file" "demo" {
  type        = "zip"
  output_path = "${path.module}/handler.zip"

  source {
    content  = "exports.handler = async () => ({ statusCode: 200 });"
    filename = "index.js"
  }
}

resource "aws_lambda_function" "demo" {
  function_name    = "tf-lambda-stream-mapping-demo"
  role             = aws_iam_role.demo.arn
  runtime          = "nodejs20.x"
  handler          = "index.handler"
  filename         = data.archive_file.demo.output_path
  source_code_hash = data.archive_file.demo.output_base64sha256
}

resource "aws_lambda_event_source_mapping" "stream" {
  function_name     = aws_lambda_function.demo.arn
  event_source_arn  = "arn:aws:kinesis:us-east-1:000000000000:stream/tf-lambda-stream-mapping-demo"
  starting_position = "TRIM_HORIZON"

  bisect_batch_on_function_error = true
  maximum_record_age_in_seconds  = 3600
  maximum_retry_attempts         = 0
  parallelization_factor         = 2
  tumbling_window_in_seconds     = 30
  function_response_types        = ["ReportBatchItemFailures"]

  destination_config {
    on_failure {
      destination_arn = "arn:aws:sqs:us-east-1:000000000000:tf-lambda-stream-mapping-dlq"
    }
  }

  filter_criteria {
    filter {
      pattern = jsonencode({ data = { kind = ["demo"] } })
    }
  }
}

resource "aws_lambda_event_source_mapping" "queue" {
  function_name    = aws_lambda_function.demo.arn
  event_source_arn = "arn:aws:sqs:us-east-1:000000000000:tf-lambda-stream-mapping-demo"

  scaling_config {
    maximum_concurrency = 5
  }

  # Read back through ListTags of the mapping's ARN.
  tags = {
    Environment = "demo"
  }
}
