# Names use hyphens instead of the fixture directory's underscores: DB cluster
# parameter group names allow only letters, digits and hyphens.
resource "aws_rds_cluster_parameter_group" "demo" {
  name        = "tf-rds-cluster-parameter-group-demo"
  family      = "aurora-postgresql15"
  description = "kumo terraform e2e"

  parameter {
    name         = "max_connections"
    value        = "100"
    apply_method = "pending-reboot"
  }

  tags = {
    env = "terraform"
  }
}

# The cluster is destroyed before the group, which cannot be deleted while the
# cluster names it.
resource "aws_rds_cluster" "demo" {
  cluster_identifier              = "tf-rds-cluster-parameter-group-cluster"
  engine                          = "aurora-postgresql"
  master_username                 = "demo"
  master_password                 = "demo-password"
  db_cluster_parameter_group_name = aws_rds_cluster_parameter_group.demo.name
  apply_immediately               = true
  skip_final_snapshot             = true
}
