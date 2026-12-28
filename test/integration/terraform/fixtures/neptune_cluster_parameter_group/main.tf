# A Neptune cluster and its instance with a subnet group and both kinds of
# parameter group, which RDS holds. Terraform destroys each group after what
# names it, as none can be deleted while in use.
resource "aws_vpc" "demo" {
  cidr_block = "10.45.0.0/16"

  tags = {
    Name = "tf-neptune-cluster-parameter-group-vpc"
  }
}

resource "aws_subnet" "a" {
  vpc_id            = aws_vpc.demo.id
  cidr_block        = "10.45.1.0/24"
  availability_zone = "us-east-1a"

  tags = {
    Name = "tf-neptune-cluster-parameter-group-a"
  }
}

resource "aws_subnet" "b" {
  vpc_id            = aws_vpc.demo.id
  cidr_block        = "10.45.2.0/24"
  availability_zone = "us-east-1b"

  tags = {
    Name = "tf-neptune-cluster-parameter-group-b"
  }
}

resource "aws_neptune_subnet_group" "demo" {
  name       = "tf-neptune-cluster-parameter-group-subnets"
  subnet_ids = [aws_subnet.a.id, aws_subnet.b.id]

  tags = {
    env = "terraform"
  }
}

resource "aws_neptune_cluster_parameter_group" "demo" {
  name        = "tf-neptune-cluster-parameter-group-demo"
  family      = "neptune1.3"
  description = "kumo terraform e2e"

  parameter {
    name         = "neptune_enable_audit_log"
    value        = "1"
    apply_method = "pending-reboot"
  }

  tags = {
    env = "terraform"
  }
}

resource "aws_neptune_parameter_group" "demo" {
  name        = "tf-neptune-cluster-parameter-group-instance"
  family      = "neptune1.3"
  description = "kumo terraform e2e"

  parameter {
    name         = "neptune_query_timeout"
    value        = "25000"
    apply_method = "pending-reboot"
  }
}

resource "aws_neptune_cluster" "demo" {
  cluster_identifier                   = "tf-neptune-cluster-parameter-group-cluster"
  engine                               = "neptune"
  neptune_cluster_parameter_group_name = aws_neptune_cluster_parameter_group.demo.name
  neptune_subnet_group_name            = aws_neptune_subnet_group.demo.name
  backup_retention_period              = 1
  preferred_backup_window              = "04:00-05:00"
  preferred_maintenance_window         = "mon:06:00-mon:07:00"
  storage_encrypted                    = true
  apply_immediately                    = true
  skip_final_snapshot                  = true
}

resource "aws_neptune_cluster_instance" "demo" {
  identifier                   = "tf-neptune-cluster-parameter-group-node"
  cluster_identifier           = aws_neptune_cluster.demo.id
  instance_class               = "db.r5.large"
  neptune_parameter_group_name = aws_neptune_parameter_group.demo.name
  preferred_maintenance_window = "mon:08:00-mon:09:00"
  apply_immediately            = true
}
