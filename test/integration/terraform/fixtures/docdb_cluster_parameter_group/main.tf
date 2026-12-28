# A DocumentDB cluster with a subnet group and a cluster parameter group, which
# RDS holds. Terraform destroys each group after the cluster that names it, as
# neither can be deleted while in use.
resource "aws_vpc" "demo" {
  cidr_block = "10.46.0.0/16"

  tags = {
    Name = "tf-docdb-cluster-parameter-group-vpc"
  }
}

resource "aws_subnet" "a" {
  vpc_id            = aws_vpc.demo.id
  cidr_block        = "10.46.1.0/24"
  availability_zone = "us-east-1a"

  tags = {
    Name = "tf-docdb-cluster-parameter-group-a"
  }
}

resource "aws_subnet" "b" {
  vpc_id            = aws_vpc.demo.id
  cidr_block        = "10.46.2.0/24"
  availability_zone = "us-east-1b"

  tags = {
    Name = "tf-docdb-cluster-parameter-group-b"
  }
}

resource "aws_docdb_subnet_group" "demo" {
  name       = "tf-docdb-cluster-parameter-group-subnets"
  subnet_ids = [aws_subnet.a.id, aws_subnet.b.id]

  tags = {
    env = "terraform"
  }
}

resource "aws_docdb_cluster_parameter_group" "demo" {
  name        = "tf-docdb-cluster-parameter-group-demo"
  family      = "docdb5.0"
  description = "kumo terraform e2e"

  parameter {
    name         = "tls"
    value        = "disabled"
    apply_method = "pending-reboot"
  }

  tags = {
    env = "terraform"
  }
}

resource "aws_docdb_cluster" "demo" {
  cluster_identifier              = "tf-docdb-cluster-parameter-group-cluster"
  engine                          = "docdb"
  master_username                 = "demo"
  master_password                 = "demo-password"
  db_cluster_parameter_group_name = aws_docdb_cluster_parameter_group.demo.name
  db_subnet_group_name            = aws_docdb_subnet_group.demo.name
  backup_retention_period         = 1
  preferred_backup_window         = "04:00-05:00"
  preferred_maintenance_window    = "mon:06:00-mon:07:00"
  storage_encrypted               = true
  apply_immediately               = true
  skip_final_snapshot             = true
}

resource "aws_docdb_cluster_instance" "demo" {
  identifier                   = "tf-docdb-cluster-parameter-group-node"
  cluster_identifier           = aws_docdb_cluster.demo.id
  instance_class               = "db.r5.large"
  preferred_maintenance_window = "mon:08:00-mon:09:00"
  apply_immediately            = true
}
