resource "aws_iam_policy" "deny" {
  name = "tf-budgets-budget-action-deny"

  policy = jsonencode({
    Version = "2012-10-17"
    Statement = [{
      Effect   = "Deny"
      Action   = "ec2:RunInstances"
      Resource = "*"
    }]
  })
}

resource "aws_iam_role" "executor" {
  name = "tf-budgets-budget-action-executor"

  assume_role_policy = jsonencode({
    Version = "2012-10-17"
    Statement = [{
      Effect    = "Allow"
      Principal = { Service = "budgets.amazonaws.com" }
      Action    = "sts:AssumeRole"
    }]
  })
}

resource "aws_budgets_budget" "cost" {
  name         = "tf-budgets-budget-action-cost"
  budget_type  = "COST"
  limit_amount = "100"
  limit_unit   = "USD"
  time_unit    = "MONTHLY"
}

resource "aws_budgets_budget_action" "deny" {
  budget_name        = aws_budgets_budget.cost.name
  action_type        = "APPLY_IAM_POLICY"
  approval_model     = "MANUAL"
  notification_type  = "ACTUAL"
  execution_role_arn = aws_iam_role.executor.arn

  action_threshold {
    action_threshold_type  = "PERCENTAGE"
    action_threshold_value = 90
  }

  definition {
    iam_action_definition {
      policy_arn = aws_iam_policy.deny.arn
      roles      = [aws_iam_role.executor.name]
    }
  }

  subscriber {
    address           = "ops@example.com"
    subscription_type = "EMAIL"
  }

  tags = {
    team = "platform"
  }
}
