# An event source mapping for a self-managed Apache Kafka cluster. The plan
# after apply must be empty, so every setting has to be read back.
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
  name               = "tf-lambda-kafka-mapping-demo"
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
  function_name    = "tf-lambda-kafka-mapping-demo"
  role             = aws_iam_role.demo.arn
  runtime          = "nodejs20.x"
  handler          = "index.handler"
  filename         = data.archive_file.demo.output_path
  source_code_hash = data.archive_file.demo.output_base64sha256
}

# batch_size is left out: the provider expects the Kafka default of 100.
resource "aws_lambda_event_source_mapping" "demo" {
  function_name     = aws_lambda_function.demo.arn
  topics            = ["tf-lambda-kafka-mapping-topic"]
  starting_position = "TRIM_HORIZON"

  self_managed_event_source {
    endpoints = {
      KAFKA_BOOTSTRAP_SERVERS = "broker1.example.com:9092,broker2.example.com:9092"
    }
  }

  self_managed_kafka_event_source_config {
    consumer_group_id = "tf-lambda-kafka-mapping-group"
  }

  source_access_configuration {
    type = "SASL_SCRAM_512_AUTH"
    uri  = "arn:aws:secretsmanager:us-east-1:000000000000:secret:tf-lambda-kafka-mapping-demo"
  }
}
