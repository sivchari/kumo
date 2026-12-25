# The provider reads each instance back by the dbi-resource-id filter and fails
# if more than one comes back, so there are two of them.
resource "aws_db_instance" "primary" {
  identifier          = "tf-rds-instance-primary"
  engine              = "mysql"
  instance_class      = "db.t3.small"
  allocated_storage   = 20
  username            = "demo"
  password            = "demo-password"
  apply_immediately   = true
  skip_final_snapshot = true

  tags = {
    env = "prod"
  }
}

resource "aws_db_instance" "secondary" {
  identifier          = "tf-rds-instance-secondary"
  engine              = "postgres"
  instance_class      = "db.t3.micro"
  allocated_storage   = 30
  username            = "demo"
  password            = "demo-password"
  apply_immediately   = true
  skip_final_snapshot = true
}

output "primary" {
  value = "${aws_db_instance.primary.identifier} ${aws_db_instance.primary.instance_class}"
}

output "secondary" {
  value = "${aws_db_instance.secondary.identifier} ${aws_db_instance.secondary.allocated_storage}"
}
