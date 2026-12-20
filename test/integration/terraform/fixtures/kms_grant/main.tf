data "aws_caller_identity" "current" {}

locals {
  grantee_principal  = "arn:aws:iam::${data.aws_caller_identity.current.account_id}:role/tf-kms-grant-grantee"
  retiring_principal = "arn:aws:iam::${data.aws_caller_identity.current.account_id}:role/tf-kms-grant-retiring"
}

resource "aws_kms_key" "grant" {
  description             = "tf-kms-grant key"
  deletion_window_in_days = 7
}

resource "aws_kms_grant" "revoke_on_delete" {
  name               = "tf-kms-grant-revoke"
  key_id             = aws_kms_key.grant.key_id
  grantee_principal  = local.grantee_principal
  retiring_principal = local.retiring_principal
  operations         = ["Encrypt", "Decrypt", "GenerateDataKey"]

  constraints {
    encryption_context_subset = {
      purpose = "tf-kms-grant"
    }
  }

  lifecycle {
    postcondition {
      condition     = self.grant_id != "" && self.grant_token != ""
      error_message = "the grant must report its ID and token"
    }
  }
}

resource "aws_kms_grant" "retire_on_delete" {
  name              = "tf-kms-grant-retire"
  key_id            = aws_kms_key.grant.arn
  grantee_principal = local.grantee_principal
  operations        = ["DescribeKey", "RetireGrant"]
  retire_on_delete  = true

  constraints {
    encryption_context_equals = {
      environment = "tf-kms-grant"
    }
  }
}

resource "aws_kms_grant" "unnamed" {
  key_id            = aws_kms_key.grant.key_id
  grantee_principal = local.grantee_principal
  operations        = ["GenerateDataKeyWithoutPlaintext", "ReEncryptFrom", "ReEncryptTo"]
}
