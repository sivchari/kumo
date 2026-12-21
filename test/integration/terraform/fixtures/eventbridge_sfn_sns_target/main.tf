resource "aws_sfn_state_machine" "target" {
  name     = "tf-eventbridge-sfn-sns-target-machine"
  role_arn = "arn:aws:iam::000000000000:role/tf-eventbridge-sfn-sns-target-role"

  definition = jsonencode({
    StartAt = "Pass"
    States = {
      Pass = {
        Type = "Pass"
        End  = true
      }
    }
  })
}

resource "aws_sns_topic" "target" {
  name = "tf-eventbridge-sfn-sns-target-topic"
}

resource "aws_cloudwatch_event_rule" "demo" {
  name          = "tf-eventbridge-sfn-sns-target-rule"
  event_pattern = "{\"source\":[\"kumo.terraform\"]}"
}

resource "aws_cloudwatch_event_target" "state_machine" {
  rule      = aws_cloudwatch_event_rule.demo.name
  target_id = "tf-eventbridge-sfn-sns-target-machine"
  arn       = aws_sfn_state_machine.target.arn
  role_arn  = "arn:aws:iam::000000000000:role/tf-eventbridge-sfn-sns-target-role"

  input_transformer {
    input_paths = {
      order = "$.detail.orderId"
    }
    input_template = "{\"order\": <order>}"
  }
}

resource "aws_cloudwatch_event_target" "topic" {
  rule      = aws_cloudwatch_event_rule.demo.name
  target_id = "tf-eventbridge-sfn-sns-target-topic"
  arn       = aws_sns_topic.target.arn

  input_transformer {
    input_paths = {
      order = "$.detail.orderId"
    }
    input_template = "{\"order\": <order>}"
  }
}
