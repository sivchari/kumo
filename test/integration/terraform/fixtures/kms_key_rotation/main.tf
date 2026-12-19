resource "aws_kms_key" "custom_period" {
  description             = "tf-kms-key-rotation custom period"
  deletion_window_in_days = 7
  enable_key_rotation     = true
  rotation_period_in_days = 180

  lifecycle {
    postcondition {
      condition     = self.enable_key_rotation && self.rotation_period_in_days == 180
      error_message = "rotation must stay enabled with the 180 day period after refresh"
    }
  }
}

resource "aws_kms_key" "default_period" {
  description             = "tf-kms-key-rotation default period"
  deletion_window_in_days = 7
  enable_key_rotation     = true

  lifecycle {
    postcondition {
      condition     = self.enable_key_rotation && self.rotation_period_in_days == 365
      error_message = "rotation must default to the 365 day period"
    }
  }
}

resource "aws_kms_key" "rotation_off" {
  description             = "tf-kms-key-rotation disabled"
  deletion_window_in_days = 7

  lifecycle {
    postcondition {
      condition     = !self.enable_key_rotation
      error_message = "rotation must stay disabled unless requested"
    }
  }
}
