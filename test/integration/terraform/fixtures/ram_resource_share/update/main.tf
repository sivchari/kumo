data "aws_caller_identity" "current" {}

# The share is renamed and retagged in place, and the OU principal is removed.
resource "aws_ram_resource_share" "this" {
  name                      = "tf-ram-resource-share-renamed"
  allow_external_principals = true

  tags = {
    Environment = "updated"
  }
}

resource "aws_ram_resource_association" "subnet" {
  resource_arn       = "arn:aws:ec2:us-east-1:${data.aws_caller_identity.current.account_id}:subnet/subnet-tframresourceshare"
  resource_share_arn = aws_ram_resource_share.this.arn
}

resource "aws_ram_principal_association" "account" {
  principal          = "111111111111"
  resource_share_arn = aws_ram_resource_share.this.arn
}

data "aws_ram_resource_share" "this" {
  name                  = aws_ram_resource_share.this.name
  resource_owner        = "SELF"
  resource_share_status = "ACTIVE"

  depends_on = [aws_ram_resource_association.subnet]

  lifecycle {
    postcondition {
      condition     = self.arn == aws_ram_resource_share.this.arn
      error_message = "the data source found another resource share"
    }

    postcondition {
      condition     = self.tags["Environment"] == "updated" && !contains(keys(self.tags), "Temporary")
      error_message = "the data source does not show the updated tags of the share"
    }
  }
}
