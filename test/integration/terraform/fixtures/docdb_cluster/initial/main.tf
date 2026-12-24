resource "aws_docdb_cluster" "demo" {
  cluster_identifier           = "tf-docdb-cluster-demo"
  engine                       = "docdb"
  master_username              = "demo"
  master_password              = "demo-password"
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

resource "aws_docdb_cluster_instance" "demo" {
  identifier                   = "tf-docdb-cluster-demo-instance"
  cluster_identifier           = aws_docdb_cluster.demo.id
  instance_class               = "db.r5.large"
  preferred_maintenance_window = "mon:08:00-mon:09:00"
  apply_immediately            = true

  tags = {
    env = "dev"
  }
}

output "cluster_arn" {
  value = aws_docdb_cluster.demo.arn
}

output "instance_arn" {
  value = aws_docdb_cluster_instance.demo.arn
}
