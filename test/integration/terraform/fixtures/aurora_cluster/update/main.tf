resource "aws_rds_cluster" "demo" {
  cluster_identifier    = "tf-aurora-cluster-demo"
  engine                = "aurora-postgresql"
  master_username       = "demo"
  master_password       = "demo-password"
  copy_tags_to_snapshot = true
  apply_immediately     = true
  skip_final_snapshot   = true

  tags = {
    env = "prod"
  }
}

resource "aws_rds_cluster_instance" "writer" {
  identifier         = "tf-aurora-cluster-demo-writer"
  cluster_identifier = aws_rds_cluster.demo.id
  engine             = aws_rds_cluster.demo.engine
  instance_class     = "db.r5.xlarge"
  apply_immediately  = true
}

# Which of the two writes was settled by the order the initial step created them
# in. Here they do not depend on each other, so that the two are modified, and
# at the end deleted, together instead of one waiting for the other.
resource "aws_rds_cluster_instance" "reader" {
  identifier                 = "tf-aurora-cluster-demo-reader"
  cluster_identifier         = aws_rds_cluster.demo.id
  engine                     = aws_rds_cluster.demo.engine
  instance_class             = "db.r5.large"
  promotion_tier             = 2
  auto_minor_version_upgrade = false
  copy_tags_to_snapshot      = true
  apply_immediately          = true

  tags = {
    env = "prod"
  }
}

# The cluster resource was read before it had instances.
data "aws_rds_cluster" "demo" {
  cluster_identifier = aws_rds_cluster.demo.id

  depends_on = [aws_rds_cluster_instance.writer, aws_rds_cluster_instance.reader]
}

output "members" {
  value = jsonencode(sort(data.aws_rds_cluster.demo.cluster_members))
}

output "writer_instance_class" {
  value = aws_rds_cluster_instance.writer.instance_class
}

output "writer_is_writer" {
  value = tostring(aws_rds_cluster_instance.writer.writer)
}

output "reader_promotion_tier" {
  value = tostring(aws_rds_cluster_instance.reader.promotion_tier)
}
