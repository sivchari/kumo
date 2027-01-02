{
  "1 load balancer": "same resource=true",
  "2 target group": "same resource=true",
  "3 listener": "same resource=true",
  "4 listener with another action": "DuplicateListener",
  "5 modify onto a used port": "DuplicateListener",
  "6 no default action": "ValidationError"
}