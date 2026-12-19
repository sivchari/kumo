resource "aws_kms_key" "primary" {
  description             = "tf-kms_multi_region_key primary"
  deletion_window_in_days = 7
  multi_region            = true

  lifecycle {
    postcondition {
      condition     = self.multi_region && startswith(self.key_id, "mrk-")
      error_message = "a multi-Region key must keep multi_region set and carry the mrk- key ID prefix"
    }
  }
}

resource "aws_kms_alias" "primary" {
  name          = "alias/tf-kms_multi_region_key-primary"
  target_key_id = aws_kms_key.primary.key_id
}

resource "aws_kms_key" "single" {
  description             = "tf-kms_multi_region_key single"
  deletion_window_in_days = 7

  lifecycle {
    postcondition {
      condition     = !self.multi_region && !startswith(self.key_id, "mrk-")
      error_message = "a single-Region key must not be multi-Region"
    }
  }
}
