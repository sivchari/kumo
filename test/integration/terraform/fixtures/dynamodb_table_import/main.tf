resource "aws_s3_bucket" "source" {
  bucket = "tf-dynamodb-table-import-source"
}

# DYNAMODB_JSON is one {"Item": {...}} document per line.
resource "aws_s3_object" "items" {
  bucket = aws_s3_bucket.source.id
  key    = "data/items.json"
  content = join("\n", [
    jsonencode({ Item = { pk = { S = "alpha" }, count = { N = "1" } } }),
    jsonencode({ Item = { pk = { S = "beta" }, count = { N = "2" } } }),
    jsonencode({ Item = { pk = { S = "gamma" }, tags = { SS = ["a", "b"] } } }),
    "",
  ])
}

resource "aws_dynamodb_table" "imported" {
  name         = "tf-dynamodb-table-import-imported"
  billing_mode = "PAY_PER_REQUEST"
  hash_key     = "pk"

  attribute {
    name = "pk"
    type = "S"
  }

  point_in_time_recovery {
    enabled = true
  }

  import_table {
    input_format           = "DYNAMODB_JSON"
    input_compression_type = "NONE"

    s3_bucket_source {
      bucket     = aws_s3_bucket.source.id
      key_prefix = "data/"
    }
  }

  depends_on = [aws_s3_object.items]
}

# The import runs behind the apply; reading an imported item proves the data
# arrived.
data "aws_dynamodb_table_item" "beta" {
  table_name = aws_dynamodb_table.imported.name
  key        = jsonencode({ pk = { S = "beta" } })

  lifecycle {
    postcondition {
      condition     = jsondecode(self.item).count.N == "2"
      error_message = "the imported item beta does not carry count 2"
    }
  }
}
