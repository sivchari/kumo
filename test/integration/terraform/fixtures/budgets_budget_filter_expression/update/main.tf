resource "aws_budgets_budget" "filtered" {
  name         = "tf-budgets-budget-filter-expression"
  budget_type  = "COST"
  limit_amount = "100"
  limit_unit   = "USD"
  time_unit    = "MONTHLY"
  metrics      = ["AmortizedCost"]

  filter_expression {
    and {
      dimensions {
        key           = "REGION"
        values        = ["us-east-1", "us-west-2"]
        match_options = ["EQUALS"]
      }
    }

    and {
      not {
        tags {
          key    = "team"
          values = ["sandbox"]
        }
      }
    }
  }
}
