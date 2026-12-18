# The group name uses hyphens instead of the fixture directory's underscores:
# DB parameter group names allow only letters, digits and hyphens.
resource "aws_db_parameter_group" "demo" {
  name        = "tf-rds-parameter-group-demo"
  family      = "mysql8.0"
  description = "kumo terraform e2e"

  # A numeric value that only applies after a reboot.
  parameter {
    name         = "max_connections"
    value        = "100"
    apply_method = "pending-reboot"
  }

  parameter {
    name         = "slow_query_log"
    value        = "1"
    apply_method = "immediate"
  }

  tags = {
    env         = "terraform"
    cost-center = "100"
  }
}

# Read the group back through the data source and fail the plan hard if the
# attributes that kumo reports do not match what was created.
data "aws_db_parameter_group" "demo" {
  name = aws_db_parameter_group.demo.name

  lifecycle {
    postcondition {
      condition     = self.family == "mysql8.0"
      error_message = "expected family mysql8.0, got ${self.family}"
    }

    postcondition {
      condition     = self.description == "kumo terraform e2e"
      error_message = "expected the description to round-trip, got ${self.description}"
    }

    postcondition {
      condition     = self.arn == aws_db_parameter_group.demo.arn
      error_message = "expected arn ${aws_db_parameter_group.demo.arn}, got ${self.arn}"
    }
  }
}
