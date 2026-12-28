# Private hosted zones. The provider reads a private zone's name servers from
# its NS record, its VPCs from GetHostedZone and each association from
# ListHostedZonesByVPC. force_destroy also calls GetDNSSEC.

resource "aws_vpc" "primary" {
  cidr_block = "10.61.0.0/16"

  tags = {
    Name = "tf-route53-private-zone-primary"
  }
}

resource "aws_vpc" "secondary" {
  cidr_block = "10.62.0.0/16"

  tags = {
    Name = "tf-route53-private-zone-secondary"
  }
}

# The vpc block is read back and must plan no changes.
resource "aws_route53_zone" "inline" {
  name          = "tf-route53-private-zone-inline.internal"
  force_destroy = true

  vpc {
    vpc_id = aws_vpc.primary.id
  }
}

resource "aws_route53_record" "inline" {
  zone_id = aws_route53_zone.inline.zone_id
  name    = "db"
  type    = "A"
  ttl     = 60
  records = ["10.61.0.10"]
}

# A second VPC added by its own resource. The provider requires the zone to
# ignore its vpc blocks then.
resource "aws_route53_zone" "shared" {
  name = "tf-route53-private-zone-shared.internal"

  vpc {
    vpc_id = aws_vpc.primary.id
  }

  lifecycle {
    ignore_changes = [vpc]
  }
}

resource "aws_route53_zone_association" "secondary" {
  zone_id = aws_route53_zone.shared.zone_id
  vpc_id  = aws_vpc.secondary.id
}

data "aws_route53_zone" "shared" {
  name         = aws_route53_zone.shared.name
  private_zone = true

  lifecycle {
    postcondition {
      condition     = self.zone_id == aws_route53_zone.shared.zone_id
      error_message = "The data source found another zone."
    }

    postcondition {
      condition     = length(self.name_servers) > 0
      error_message = "The private zone has no name servers."
    }
  }
}
