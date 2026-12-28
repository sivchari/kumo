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
  name               = "tf-lambda-function-demo"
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
  function_name    = "tf-lambda-function-demo"
  role             = aws_iam_role.demo.arn
  runtime          = "nodejs20.x"
  handler          = "index.handler"
  filename         = data.archive_file.demo.output_path
  source_code_hash = data.archive_file.demo.output_base64sha256
  kms_key_arn      = "arn:aws:kms:us-east-1:000000000000:key/tf-lambda-function-demo"

  environment {
    variables = {
      APP_ENV = "test"
    }
  }

  # kumo only keeps these settings; the empty second plan shows that each one is
  # read back.
  dead_letter_config {
    target_arn = "arn:aws:sqs:us-east-1:000000000000:tf-lambda-function-dlq"
  }

  ephemeral_storage {
    size = 1024
  }

  # The system log level and the log group are left to Lambda's defaults.
  logging_config {
    log_format            = "JSON"
    application_log_level = "DEBUG"
  }

  tracing_config {
    mode = "Active"
  }

  vpc_config {
    subnet_ids         = ["subnet-0123456789abcdef0"]
    security_group_ids = ["sg-0123456789abcdef0"]
  }

  tags = {
    env = "terraform"
  }
}

data "archive_file" "snapstart" {
  type        = "zip"
  output_path = "${path.module}/snapstart.zip"

  source {
    content  = "def handler(event, context):\n    return {}\n"
    filename = "index.py"
  }
}

# SnapStart takes a Java, Python or .NET runtime and at most 512 MB of /tmp, so
# it has a function of its own.
resource "aws_lambda_function" "snapstart" {
  function_name    = "tf-lambda-function-snapstart"
  role             = aws_iam_role.demo.arn
  runtime          = "python3.12"
  handler          = "index.handler"
  filename         = data.archive_file.snapstart.output_path
  source_code_hash = data.archive_file.snapstart.output_base64sha256

  snap_start {
    apply_on = "PublishedVersions"
  }
}

# kumo asks no registry, so the image does not have to exist.
resource "aws_lambda_function" "image" {
  function_name = "tf-lambda-function-image"
  role          = aws_iam_role.demo.arn
  package_type  = "Image"
  image_uri     = "000000000000.dkr.ecr.us-east-1.amazonaws.com/tf-lambda-function-image:latest"

  image_config {
    command           = ["app.handler"]
    entry_point       = ["/entrypoint.sh"]
    working_directory = "/var/task"
  }
}

output "function_name" {
  value = aws_lambda_function.demo.function_name
}
