# RDS identifiers take no underscores, so the names spell the directory with hyphens.
resource "aws_db_instance" "source" {
  identifier          = "tf-rds-db-snapshot-source"
  engine              = "mysql"
  instance_class      = "db.t3.micro"
  allocated_storage   = 20
  username            = "admin"
  password            = "tfRdsSnapshotPassword1"
  skip_final_snapshot = true
}

resource "aws_db_snapshot" "shared" {
  db_instance_identifier = aws_db_instance.source.identifier
  db_snapshot_identifier = "tf-rds-db-snapshot-shared"
  shared_accounts        = ["123456789012"]

  tags = {
    env = "test"
  }
}
