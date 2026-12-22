resource "aws_budgets_budget" "cost" {
  name              = "tf-budgets-budget-cost"
  budget_type       = "COST"
  limit_amount      = "250"
  limit_unit        = "USD"
  time_unit         = "MONTHLY"
  time_period_start = "2024-01-01_00:00"

  cost_filter {
    name = "Service"
    values = [
      "Amazon Elastic Compute Cloud - Compute",
      "Amazon Relational Database Service",
    ]
  }

  notification {
    comparison_operator        = "GREATER_THAN"
    threshold                  = 90
    threshold_type             = "PERCENTAGE"
    notification_type          = "FORECASTED"
    subscriber_email_addresses = ["ops@example.com", "finance@example.com"]
  }

  tags = {
    owner = "finops"
  }
}

resource "aws_budgets_budget" "auto_adjust" {
  name        = "tf-budgets-budget-auto-adjust"
  budget_type = "COST"
  time_unit   = "MONTHLY"

  auto_adjust_data {
    auto_adjust_type = "HISTORICAL"

    historical_options {
      budget_adjustment_period = 6
    }
  }
}

resource "aws_budgets_budget" "forecast" {
  name        = "tf-budgets-budget-forecast"
  budget_type = "COST"
  time_unit   = "MONTHLY"

  auto_adjust_data {
    auto_adjust_type = "FORECAST"
  }
}
