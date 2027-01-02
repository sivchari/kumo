# The provider removes the old index and adds the new one with UpdateTable.
resource "aws_dynamodb_table" "demo" {
  name         = "tf-dynamodb-table-gsi-demo"
  billing_mode = "PAY_PER_REQUEST"
  hash_key     = "pk"

  attribute {
    name = "pk"
    type = "S"
  }

  attribute {
    name = "status"
    type = "S"
  }

  global_secondary_index {
    name               = "by-status"
    hash_key           = "status"
    projection_type    = "INCLUDE"
    non_key_attributes = ["owner"]
  }

  tags = {
    env = "terraform"
  }
}
