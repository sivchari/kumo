resource "aws_neptune_cluster" "demo" {
  cluster_identifier           = "tf-neptune-cluster-demo"
  engine                       = "neptune"
  backup_retention_period      = 1
  preferred_backup_window      = "04:00-05:00"
  preferred_maintenance_window = "mon:06:00-mon:07:00"
  storage_encrypted            = true
  apply_immediately            = true
  skip_final_snapshot          = true

  tags = {
    env   = "dev"
    owner = "kumo"
  }
}

resource "aws_neptune_cluster_instance" "demo" {
  identifier                   = "tf-neptune-cluster-demo-instance"
  cluster_identifier           = aws_neptune_cluster.demo.id
  instance_class               = "db.r5.large"
  preferred_maintenance_window = "mon:08:00-mon:09:00"
  apply_immediately            = true

  tags = {
    env = "dev"
  }
}

output "cluster_arn" {
  value = aws_neptune_cluster.demo.arn
}

output "instance_arn" {
  value = aws_neptune_cluster_instance.demo.arn
}
