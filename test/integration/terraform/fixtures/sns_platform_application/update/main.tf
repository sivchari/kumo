resource "aws_sns_topic" "failures" {
  name = "tf-sns-platform-application-failures"
}

resource "aws_sns_topic" "created" {
  name = "tf-sns-platform-application-created"
}

# The credential rotates, a second event topic is added and the sample rate
# changes, which goes through SetPlatformApplicationAttributes.
resource "aws_sns_platform_application" "demo" {
  name                             = "tf-sns-platform-application-demo"
  platform                         = "GCM"
  platform_credential              = "tf-sns-platform-application-rotated-api-key"
  event_delivery_failure_topic_arn = aws_sns_topic.failures.arn
  event_endpoint_created_topic_arn = aws_sns_topic.created.arn
  success_feedback_sample_rate     = 50
}

output "platform" {
  value = aws_sns_platform_application.demo.platform
}

output "created_topic_matches" {
  value = aws_sns_platform_application.demo.event_endpoint_created_topic_arn == aws_sns_topic.created.arn ? "yes" : "no"
}
