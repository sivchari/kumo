{
  "1 default": [
    "access_logs.s3.bucket=",
    "access_logs.s3.enabled=false",
    "access_logs.s3.prefix=",
    "deletion_protection.enabled=false",
    "idle_timeout.timeout_seconds=60",
    "load_balancing.cross_zone.enabled=true",
    "routing.http.drop_invalid_header_fields.enabled=false",
    "routing.http2.enabled=true"
  ],
  "2 answer to a second change": [
    "access_logs.s3.bucket=logs",
    "access_logs.s3.enabled=false",
    "access_logs.s3.prefix=",
    "deletion_protection.enabled=true",
    "idle_timeout.timeout_seconds=120",
    "load_balancing.cross_zone.enabled=true",
    "routing.http.drop_invalid_header_fields.enabled=false",
    "routing.http2.enabled=true"
  ],
  "3 read back": [
    "access_logs.s3.bucket=logs",
    "access_logs.s3.enabled=false",
    "access_logs.s3.prefix=",
    "deletion_protection.enabled=true",
    "idle_timeout.timeout_seconds=120",
    "load_balancing.cross_zone.enabled=true",
    "routing.http.drop_invalid_header_fields.enabled=false",
    "routing.http2.enabled=true"
  ]
}