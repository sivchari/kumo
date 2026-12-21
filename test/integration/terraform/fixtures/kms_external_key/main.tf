# 256-bit AES key material (base64 of 32 bytes). Test data only.
resource "aws_kms_external_key" "imported" {
  description             = "tf-kms_external_key-imported"
  deletion_window_in_days = 7
  key_material_base64     = "MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY="
  enabled                 = true

  lifecycle {
    postcondition {
      condition = (
        self.key_state == "Enabled" &&
        self.enabled &&
        self.expiration_model == "KEY_MATERIAL_DOES_NOT_EXPIRE" &&
        self.key_usage == "ENCRYPT_DECRYPT"
      )
      error_message = "an external key with imported material must be Enabled and never expire"
    }
  }
}

# Without key material the key waits for an import.
resource "aws_kms_external_key" "pending" {
  description             = "tf-kms_external_key-pending"
  deletion_window_in_days = 7
  enabled                 = false

  lifecycle {
    postcondition {
      condition     = self.key_state == "PendingImport" && !self.enabled
      error_message = "an external key without key material must stay PendingImport"
    }
  }
}

resource "aws_kms_alias" "imported" {
  name          = "alias/tf-kms_external_key-imported"
  target_key_id = aws_kms_external_key.imported.id
}
