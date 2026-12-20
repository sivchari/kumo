# Key pairs imported from public keys generated with ssh-keygen. The no-changes
# plan after apply checks that DescribeKeyPairs reads back the tags and the key
# type, and expected_outputs.json pins the fingerprints to what AWS computes
# for an imported key: the MD5 digest of the DER public key for RSA
# (openssl rsa -pubin -outform DER | openssl md5 -c) and the base64 encoded
# SHA-256 digest for ED25519.
resource "aws_key_pair" "rsa" {
  key_name   = "tf-ec2-key-pair-rsa"
  public_key = "ssh-rsa AAAAB3NzaC1yc2EAAAADAQABAAABAQC5+7fIn+bWlOquT0t+pjUcYMrxv25kch7oh4budvfr+ORIe85H7TVVIx1BmogZHyH6L5MzefCM9WGuAH67v+ekncupciiMxRT3PWor/m4s+axIcWfI9tdq04xAXTPOMA9xamtf1QPjY2N3ExO84KNUnvAXtazjRj0pkShyDo/kEiYrqlL7e7nmyTDHycVMa7XxNGruHxE87cyhlEPOxau0YbndBVrjFYHmOq9yoqV3zlppu2nj2xJzarpyw6qO5p0qtF8Eed6mMGTsvhrdNeTq2pR8q2KqDBatL79v1Wqbv5XPt3I7i5hV1U8ySFPd0OsGpjtwloKL4BDk7b7aj207 kumo-test"

  tags = {
    Name = "tf-ec2-key-pair-rsa"
  }
}

resource "aws_key_pair" "ed25519" {
  key_name   = "tf-ec2-key-pair-ed25519"
  public_key = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIId3+mH1jL1r2+39OMkV0NKu6w7N+EM3Lud8VjcWMW8p kumo-test"
}

data "aws_key_pair" "rsa" {
  key_name           = aws_key_pair.rsa.key_name
  include_public_key = true

  lifecycle {
    postcondition {
      condition     = self.key_pair_id == aws_key_pair.rsa.key_pair_id && self.fingerprint == aws_key_pair.rsa.fingerprint && startswith(self.public_key, "ssh-rsa ")
      error_message = "the imported key pair is not read back: ${jsonencode(self)}"
    }
  }
}

output "rsa_fingerprint" {
  value = aws_key_pair.rsa.fingerprint
}

output "ed25519_fingerprint" {
  value = aws_key_pair.ed25519.fingerprint
}
