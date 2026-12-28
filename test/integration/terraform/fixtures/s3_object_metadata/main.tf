resource "aws_s3_bucket" "demo" {
  bucket = "tf-s3-object-metadata-demo"
}

# The provider refreshes each of these from HeadObject, so the second plan is
# empty only when kumo returns what was stored.
resource "aws_s3_object" "page" {
  bucket              = aws_s3_bucket.demo.id
  key                 = "page.html"
  content             = "<p>hello from terraform</p>"
  content_type        = "text/html"
  cache_control       = "max-age=3600"
  content_disposition = "inline"
  content_encoding    = "identity"
  content_language    = "en"
  website_redirect    = "/index.html"
  storage_class       = "STANDARD_IA"
}
