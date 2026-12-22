data "aws_partition" "current" {}

resource "aws_acmpca_certificate_authority" "root" {
  type = "ROOT"

  certificate_authority_configuration {
    key_algorithm     = "RSA_2048"
    signing_algorithm = "SHA256WITHRSA"

    subject {
      common_name  = "tf-acmpca_root_ca-root"
      organization = "kumo"
    }
  }

  permanent_deletion_time_in_days = 7

  tags = {
    Name = "tf-acmpca_root_ca-root"
  }
}

resource "aws_acmpca_certificate" "root" {
  certificate_authority_arn   = aws_acmpca_certificate_authority.root.arn
  certificate_signing_request = aws_acmpca_certificate_authority.root.certificate_signing_request
  signing_algorithm           = "SHA256WITHRSA"
  template_arn                = "arn:${data.aws_partition.current.partition}:acm-pca:::template/RootCACertificate/V1"

  validity {
    type  = "YEARS"
    value = 10
  }
}

resource "aws_acmpca_certificate_authority_certificate" "root" {
  certificate_authority_arn = aws_acmpca_certificate_authority.root.arn
  certificate               = aws_acmpca_certificate.root.certificate
  certificate_chain         = aws_acmpca_certificate.root.certificate_chain
}

resource "aws_acmpca_certificate" "end_entity" {
  certificate_authority_arn = aws_acmpca_certificate_authority.root.arn
  signing_algorithm         = "SHA256WITHRSA"

  # The private key of this request was discarded when it was generated.
  certificate_signing_request = <<-EOT
    -----BEGIN CERTIFICATE REQUEST-----
    MIICazCCAVMCAQAwJjEkMCIGA1UEAwwbdGYtYWNtcGNhLXJvb3QtY2Eua3Vtby50
    ZXN0MIIBIjANBgkqhkiG9w0BAQEFAAOCAQ8AMIIBCgKCAQEAwKfF8Z6yNUgSxQUS
    9kNqk8n6NBbmQYLQWicb3Ua1vm6nGDlxmkEztOsNjNJkiZcwDsC2Vq5tOYjYeBt5
    xAaD1DaMh3OMAYsy6ACvKAqx/FLve0Wy1hBwq60vhH68iNs/wAAF2OISdeoHJlYz
    M+AGeZuFq5NXt6sthndVn9ozMbDotKXd8m9js3vtsfGQlQZo/dgUQfIw1Q59UGR3
    EP+cIUlGFzL+kxPfypemUHsvZJb3Qd+rElSFdleyAaB16qIccsPgfKfl6JFgk5Em
    eKF9LS06/nMaXIVcUzO9jPof1eccZCgospIpT59mKC2MYG52AX0Qpm8xe29g2z95
    INvJRQIDAQABoAAwDQYJKoZIhvcNAQELBQADggEBAIkjO5/AjNCc2bomsF6+bFF4
    rgJArKWy0TelQrsgl5SfKSUFVqI/FZytBLaCF8RmBwq/rK1frV+l2DdEI+S14V2L
    tkZGrl2wRw2jjTaOiyHr2t9dF8jVAhNnHTJhAM8byxGzu3KuQfky4C25iDZ2JKJA
    fDUOrPVsrFPJ0ybXxX39LJsH+E725+QDz/AyiCMTwiOcTPEjF0ML4aJoJQ+Q2s7H
    BV8y4kDfoQwaXXKVXODOWZbgEVNATuT24j5EZOg/ruFAG/+JIGrwb1M+PXWe4qIo
    1NG7RjubJ1IfxZs20zaczzXELE8OSKi71T8SUJl2NQDJfZKJ2wttWLPW7Z576dA=
    -----END CERTIFICATE REQUEST-----
  EOT

  validity {
    type  = "DAYS"
    value = 30
  }

  depends_on = [aws_acmpca_certificate_authority_certificate.root]

  lifecycle {
    postcondition {
      condition     = trimspace(self.certificate_chain) == trimspace(aws_acmpca_certificate.root.certificate)
      error_message = "the chain of the end-entity certificate must be the root certificate"
    }
  }
}
