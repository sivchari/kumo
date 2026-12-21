resource "aws_sns_topic" "failures" {
  name = "tf-sns-platform-application-failures"
}

# A GCM application has a credential and no principal.
resource "aws_sns_platform_application" "demo" {
  name                             = "tf-sns-platform-application-demo"
  platform                         = "GCM"
  platform_credential              = "tf-sns-platform-application-api-key"
  event_delivery_failure_topic_arn = aws_sns_topic.failures.arn
  success_feedback_sample_rate     = 10
}

output "platform" {
  value = aws_sns_platform_application.demo.platform
}

output "failure_topic_matches" {
  value = aws_sns_platform_application.demo.event_delivery_failure_topic_arn == aws_sns_topic.failures.arn ? "yes" : "no"
}
