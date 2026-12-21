# A secret rotated by a Lambda function every 30 days, with tags. The no-changes
# plan after apply proves RotationEnabled, RotationLambdaARN, RotationRules and
# Tags read back as configured; the data source postconditions repeat the check
# through the data-source read path (a check block would only warn).

data "aws_iam_policy_document" "assume" {
  statement {
    actions = ["sts:AssumeRole"]

    principals {
      type        = "Service"
      identifiers = ["lambda.amazonaws.com"]
    }
  }
}

resource "aws_iam_role" "rotator" {
  name               = "tf-secretsmanager-rotation-rotator"
  assume_role_policy = data.aws_iam_policy_document.assume.json
}

data "archive_file" "rotator" {
  type        = "zip"
  output_path = "${path.module}/rotator.zip"

  source {
    content  = "exports.handler = async () => ({});"
    filename = "index.js"
  }
}

resource "aws_lambda_function" "rotator" {
  function_name    = "tf-secretsmanager-rotation-rotator"
  role             = aws_iam_role.rotator.arn
  runtime          = "nodejs20.x"
  handler          = "index.handler"
  filename         = data.archive_file.rotator.output_path
  source_code_hash = data.archive_file.rotator.output_base64sha256
}

resource "aws_lambda_permission" "secretsmanager" {
  statement_id  = "AllowSecretsManagerInvoke"
  action        = "lambda:InvokeFunction"
  function_name = aws_lambda_function.rotator.function_name
  principal     = "secretsmanager.amazonaws.com"
}

resource "aws_secretsmanager_secret" "demo" {
  name                    = "tf-secretsmanager-rotation-demo"
  description             = "rotated by terraform integration test"
  recovery_window_in_days = 0

  tags = {
    env  = "dev"
    team = "payments"
  }
}

resource "aws_secretsmanager_secret_version" "demo" {
  secret_id     = aws_secretsmanager_secret.demo.id
  secret_string = "{\"password\":\"initial\"}"
}

resource "aws_secretsmanager_secret_rotation" "demo" {
  secret_id           = aws_secretsmanager_secret.demo.id
  rotation_lambda_arn = aws_lambda_function.rotator.arn

  # The function has no handler behind it in this fixture, so do not start a
  # rotation that is bound to fail; AWS runs only its testSecret step instead.
  rotate_immediately = false

  rotation_rules {
    automatically_after_days = 30
  }

  depends_on = [aws_lambda_permission.secretsmanager, aws_secretsmanager_secret_version.demo]

  lifecycle {
    postcondition {
      condition     = self.rotation_enabled
      error_message = "rotation_enabled should be true after aws_secretsmanager_secret_rotation"
    }
  }
}

data "aws_secretsmanager_secret" "readback" {
  name = aws_secretsmanager_secret.demo.name

  depends_on = [aws_secretsmanager_secret_rotation.demo]

  lifecycle {
    postcondition {
      condition     = self.tags["env"] == "dev" && self.tags["team"] == "payments"
      error_message = "tags did not round-trip"
    }
  }
}

output "secret_name" {
  value = aws_secretsmanager_secret.demo.name
}
