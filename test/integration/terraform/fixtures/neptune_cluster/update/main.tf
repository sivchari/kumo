resource "aws_neptune_cluster" "demo" {
  cluster_identifier                  = "tf-neptune-cluster-demo"
  engine                              = "neptune"
  backup_retention_period             = 5
  preferred_backup_window             = "02:00-03:00"
  preferred_maintenance_window        = "tue:06:00-tue:07:00"
  copy_tags_to_snapshot               = true
  enable_cloudwatch_logs_exports      = ["audit"]
  iam_database_authentication_enabled = true
  storage_encrypted                   = true
  apply_immediately                   = true
  skip_final_snapshot                 = true

  tags = {
    env  = "prod"
    team = "data"
  }
}

resource "aws_neptune_cluster_instance" "demo" {
  identifier                   = "tf-neptune-cluster-demo-instance"
  cluster_identifier           = aws_neptune_cluster.demo.id
  instance_class               = "db.r5.xlarge"
  preferred_maintenance_window = "tue:08:00-tue:09:00"
  auto_minor_version_upgrade   = false
  promotion_tier               = 2
  apply_immediately            = true

  tags = {
    env = "prod"
  }
}

output "cluster_tags" {
  value = jsonencode(aws_neptune_cluster.demo.tags_all)
}

output "instance_class" {
  value = aws_neptune_cluster_instance.demo.instance_class
}
