locals {
  origin_id = "tf-cloudfront-function-lifecycle-origin"

  # Managed CachingDisabled cache policy.
  caching_disabled_policy_id = "4135ea2d-6df8-44a3-9df3-4b5a84be39ad"

  request_code = <<-EOT
    function handler(event) {
      var request = event.request;
      request.headers["x-kumo-function"] = { value: "v2" };
      return request;
    }
  EOT
}

resource "aws_cloudfront_function" "request" {
  name    = "tf-cloudfront-function-lifecycle-request"
  runtime = "cloudfront-js-2.0"
  comment = "viewer request, updated"
  code    = local.request_code
  publish = true

  lifecycle {
    postcondition {
      condition     = self.live_stage_etag == self.etag
      error_message = "publishing must give the LIVE stage the DEVELOPMENT ETag, got etag ${self.etag} and live_stage_etag ${self.live_stage_etag}"
    }
  }
}

resource "aws_cloudfront_function" "response" {
  name    = "tf-cloudfront-function-lifecycle-response"
  runtime = "cloudfront-js-1.0"
  code    = <<-EOT
    function handler(event) {
      return event.response;
    }
  EOT
  publish = true
}

resource "aws_cloudfront_distribution" "this" {
  comment             = "tf-cloudfront-function-lifecycle"
  enabled             = true
  wait_for_deployment = false

  origin {
    origin_id   = local.origin_id
    domain_name = "origin.example.com"

    custom_origin_config {
      http_port              = 80
      https_port             = 443
      origin_protocol_policy = "http-only"
      origin_ssl_protocols   = ["TLSv1.2"]
    }
  }

  default_cache_behavior {
    target_origin_id       = local.origin_id
    viewer_protocol_policy = "allow-all"
    allowed_methods        = ["GET", "HEAD"]
    cached_methods         = ["GET", "HEAD"]
    cache_policy_id        = local.caching_disabled_policy_id

    function_association {
      event_type   = "viewer-request"
      function_arn = aws_cloudfront_function.request.arn
    }
  }

  ordered_cache_behavior {
    path_pattern           = "/api/*"
    target_origin_id       = local.origin_id
    viewer_protocol_policy = "redirect-to-https"
    allowed_methods        = ["GET", "HEAD"]
    cached_methods         = ["GET", "HEAD"]
    cache_policy_id        = local.caching_disabled_policy_id

    function_association {
      event_type   = "viewer-response"
      function_arn = aws_cloudfront_function.response.arn
    }
  }

  restrictions {
    geo_restriction {
      restriction_type = "none"
    }
  }

  viewer_certificate {
    cloudfront_default_certificate = true
  }

  lifecycle {
    postcondition {
      condition = (
        length(self.default_cache_behavior[0].function_association) == 1 &&
        one(self.default_cache_behavior[0].function_association).function_arn == aws_cloudfront_function.request.arn
      )
      error_message = "the default cache behavior must read back its viewer-request function association"
    }

    postcondition {
      condition = (
        length(self.ordered_cache_behavior[0].function_association) == 1 &&
        one(self.ordered_cache_behavior[0].function_association).event_type == "viewer-response"
      )
      error_message = "the ordered cache behavior must read back its viewer-response function association"
    }
  }
}

# Read the LIVE stage after the distribution exists: an associated function
# is DEPLOYED and runs the published code.
data "aws_cloudfront_function" "request_live" {
  name  = aws_cloudfront_function.request.name
  stage = "LIVE"

  depends_on = [aws_cloudfront_distribution.this]

  lifecycle {
    postcondition {
      condition     = self.status == "DEPLOYED"
      error_message = "an associated function must be DEPLOYED, got ${self.status}"
    }

    postcondition {
      condition     = self.code == local.request_code
      error_message = "the LIVE stage must hold the code published by the update"
    }
  }
}
