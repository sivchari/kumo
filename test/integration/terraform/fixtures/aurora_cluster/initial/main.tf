resource "aws_rds_cluster" "demo" {
  cluster_identifier  = "tf-aurora-cluster-demo"
  engine              = "aurora-postgresql"
  master_username     = "demo"
  master_password     = "demo-password"
  apply_immediately   = true
  skip_final_snapshot = true

  tags = {
    env = "dev"
  }
}

resource "aws_rds_cluster_instance" "writer" {
  identifier         = "tf-aurora-cluster-demo-writer"
  cluster_identifier = aws_rds_cluster.demo.id
  engine             = aws_rds_cluster.demo.engine
  instance_class     = "db.r5.large"
  apply_immediately  = true
}

# Created after the writer, so that it is settled which of the two writes.
resource "aws_rds_cluster_instance" "reader" {
  identifier         = "tf-aurora-cluster-demo-reader"
  cluster_identifier = aws_rds_cluster.demo.id
  engine             = aws_rds_cluster.demo.engine
  instance_class     = "db.r5.large"
  promotion_tier     = 1
  apply_immediately  = true

  tags = {
    env = "dev"
  }

  depends_on = [aws_rds_cluster_instance.writer]
}

# The cluster resource was read before it had instances.
data "aws_rds_cluster" "demo" {
  cluster_identifier = aws_rds_cluster.demo.id

  depends_on = [aws_rds_cluster_instance.reader]
}

output "engine_mode" {
  value = aws_rds_cluster.demo.engine_mode
}

output "members" {
  value = jsonencode(sort(data.aws_rds_cluster.demo.cluster_members))
}

output "writer_is_writer" {
  value = tostring(aws_rds_cluster_instance.writer.writer)
}

output "reader_is_writer" {
  value = tostring(aws_rds_cluster_instance.reader.writer)
}
