# Endpoint services looked up with aws_vpc_endpoint_service, and the endpoints
# created from what they report.
data "aws_vpc_endpoint_service" "s3" {
  service      = "s3"
  service_type = "Gateway"

  lifecycle {
    postcondition {
      condition     = self.service_name == "com.amazonaws.us-east-1.s3" && self.service_type == "Gateway" && self.owner == "amazon"
      error_message = "unexpected gateway service of S3"
    }
  }
}

data "aws_vpc_endpoint_service" "ssm" {
  service = "ssm"

  lifecycle {
    postcondition {
      condition     = self.service_type == "Interface" && self.private_dns_name == "ssm.us-east-1.amazonaws.com"
      error_message = "unexpected interface service of SSM"
    }

    postcondition {
      condition     = contains(self.availability_zones, "us-east-1a") && self.vpc_endpoint_policy_supported
      error_message = "unexpected zones or policy support of SSM"
    }
  }
}

data "aws_vpc_endpoint_service" "ecr_api" {
  service_name = "com.amazonaws.us-east-1.ecr.api"

  lifecycle {
    postcondition {
      condition     = self.private_dns_name == "api.ecr.us-east-1.amazonaws.com"
      error_message = "unexpected private DNS name of ECR"
    }
  }
}

resource "aws_vpc" "demo" {
  cidr_block           = "10.57.0.0/16"
  enable_dns_hostnames = true

  tags = {
    Name = "tf-ec2_vpc_endpoint_services-demo"
  }
}

resource "aws_subnet" "a" {
  vpc_id            = aws_vpc.demo.id
  cidr_block        = "10.57.1.0/24"
  availability_zone = sort(data.aws_vpc_endpoint_service.ssm.availability_zones)[0]

  tags = {
    Name = "tf-ec2_vpc_endpoint_services-a"
  }
}

resource "aws_vpc_endpoint" "s3" {
  vpc_id            = aws_vpc.demo.id
  service_name      = data.aws_vpc_endpoint_service.s3.service_name
  vpc_endpoint_type = data.aws_vpc_endpoint_service.s3.service_type

  tags = {
    Name = "tf-ec2_vpc_endpoint_services-s3"
  }
}

resource "aws_vpc_endpoint" "ssm" {
  vpc_id              = aws_vpc.demo.id
  service_name        = data.aws_vpc_endpoint_service.ssm.service_name
  vpc_endpoint_type   = data.aws_vpc_endpoint_service.ssm.service_type
  private_dns_enabled = true
  subnet_ids          = [aws_subnet.a.id]

  tags = {
    Name = "tf-ec2_vpc_endpoint_services-ssm"
  }
}
