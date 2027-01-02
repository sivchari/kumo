resource "aws_dynamodb_table" "demo" {
  name         = "tf-dynamodb-table-gsi-demo"
  billing_mode = "PAY_PER_REQUEST"
  hash_key     = "pk"

  attribute {
    name = "pk"
    type = "S"
  }

  attribute {
    name = "owner"
    type = "S"
  }

  global_secondary_index {
    name            = "by-owner"
    hash_key        = "owner"
    projection_type = "KEYS_ONLY"
  }

  tags = {
    env = "terraform"
  }
}
