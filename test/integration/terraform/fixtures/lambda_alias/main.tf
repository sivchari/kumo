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
  name               = "tf-lambda-alias-demo"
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
  function_name    = "tf-lambda-alias-demo"
  role             = aws_iam_role.demo.arn
  runtime          = "nodejs20.x"
  handler          = "index.handler"
  filename         = data.archive_file.demo.output_path
  source_code_hash = data.archive_file.demo.output_base64sha256
  publish          = true

  lifecycle {
    postcondition {
      condition     = self.version != "$LATEST" && endswith(self.qualified_arn, ":${self.version}")
      error_message = "publish = true did not publish a version."
    }
  }
}

resource "aws_lambda_alias" "live" {
  name             = "live"
  description      = "published version"
  function_name    = aws_lambda_function.demo.function_name
  function_version = aws_lambda_function.demo.version

  lifecycle {
    postcondition {
      condition     = endswith(self.arn, ":function:tf-lambda-alias-demo:live")
      error_message = "The alias ARN is not qualified with the alias."
    }
  }
}

resource "aws_lambda_permission" "live" {
  statement_id  = "tf-lambda-alias-demo"
  action        = "lambda:InvokeFunction"
  function_name = aws_lambda_function.demo.function_name
  qualifier     = aws_lambda_alias.live.name
  principal     = "s3.amazonaws.com"
}

output "function_name" {
  value = aws_lambda_function.demo.function_name
}
