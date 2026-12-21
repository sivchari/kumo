# Same secret, now rotated on a cron schedule with a rotation window and with
# its tags edited in place (env changed, team removed, owner added). The update
# goes through RotateSecret, TagResource and UntagResource, and the no-changes
# plan afterwards must still hold.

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
    env   = "prod"
    owner = "platform"
  }
}

resource "aws_secretsmanager_secret_version" "demo" {
  secret_id     = aws_secretsmanager_secret.demo.id
  secret_string = "{\"password\":\"initial\"}"
}

resource "aws_secretsmanager_secret_rotation" "demo" {
  secret_id           = aws_secretsmanager_secret.demo.id
  rotation_lambda_arn = aws_lambda_function.rotator.arn
  rotate_immediately  = false

  rotation_rules {
    schedule_expression = "cron(0 4 * * ? *)"
    duration            = "2h"
  }

  depends_on = [aws_lambda_permission.secretsmanager, aws_secretsmanager_secret_version.demo]

  lifecycle {
    postcondition {
      condition     = self.rotation_enabled
      error_message = "rotation_enabled should still be true after the schedule changed"
    }
  }
}

data "aws_secretsmanager_secret" "readback" {
  name = aws_secretsmanager_secret.demo.name

  depends_on = [aws_secretsmanager_secret_rotation.demo]

  lifecycle {
    postcondition {
      condition     = self.tags["env"] == "prod" && self.tags["owner"] == "platform" && !contains(keys(self.tags), "team")
      error_message = "tags did not round-trip after the update"
    }
  }
}

output "secret_name" {
  value = aws_secretsmanager_secret.demo.name
}
