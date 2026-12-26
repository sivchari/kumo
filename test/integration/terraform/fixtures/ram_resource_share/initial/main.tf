data "aws_caller_identity" "current" {}

resource "aws_ram_resource_share" "this" {
  name                      = "tf-ram-resource-share-demo"
  allow_external_principals = true

  tags = {
    Environment = "test"
    Temporary   = "yes"
  }
}

# RAM does not check that the resource exists, so the fixture needs no VPC.
resource "aws_ram_resource_association" "subnet" {
  resource_arn       = "arn:aws:ec2:us-east-1:${data.aws_caller_identity.current.account_id}:subnet/subnet-tframresourceshare"
  resource_share_arn = aws_ram_resource_share.this.arn
}

resource "aws_ram_principal_association" "account" {
  principal          = "111111111111"
  resource_share_arn = aws_ram_resource_share.this.arn
}

resource "aws_ram_principal_association" "ou" {
  principal          = "arn:aws:organizations::${data.aws_caller_identity.current.account_id}:ou/o-tframexample/ou-root-tframexample"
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
      condition     = self.tags["Environment"] == "test"
      error_message = "the data source does not show the tags of the share"
    }
  }
}
