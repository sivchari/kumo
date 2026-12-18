# Region and availability zone discovery. Most VPC configurations read these
# data sources before creating anything, so a missing DescribeRegions or
# DescribeAvailabilityZones fails the plan. The postconditions fail the plan
# hard (a check block would only warn).
data "aws_region" "current" {
  lifecycle {
    postcondition {
      condition     = self.name != "" && self.endpoint == "ec2.${self.name}.amazonaws.com"
      error_message = "unexpected region read-back: ${jsonencode(self)}"
    }
  }
}

data "aws_regions" "enabled" {
  lifecycle {
    postcondition {
      condition     = contains(self.names, data.aws_region.current.name)
      error_message = "current region ${data.aws_region.current.name} missing from ${jsonencode(self.names)}"
    }
  }
}

data "aws_availability_zones" "available" {
  state = "available"

  lifecycle {
    postcondition {
      condition     = length(self.names) > 0 && length(self.names) == length(self.zone_ids)
      error_message = "expected at least one availability zone with a zone id, got names=${jsonencode(self.names)} zone_ids=${jsonencode(self.zone_ids)}"
    }

    postcondition {
      condition     = alltrue([for n in self.names : startswith(n, data.aws_region.current.name)])
      error_message = "availability zones ${jsonencode(self.names)} do not belong to ${data.aws_region.current.name}"
    }
  }
}

output "region_name" {
  value = data.aws_region.current.name
}
