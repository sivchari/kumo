package route53

import "net/http"

// The types of resources that take tags.
const (
	resourceHostedZone        = "hostedzone"
	resourceHealthCheck       = "healthcheck"
	resourceHealthCheckSource = "healthchecksource"
)

// maxTags is the most tags a resource has, and the most a request adds or
// removes.
const maxTags = 10

// The errors of tags of health checks.
var (
	errNoSuchHealthCheck = &apiError{
		http.StatusNotFound, "NoSuchHealthCheck", "No health check exists with the specified ID.",
	}
	errNoSuchHealthCheckSource = &apiError{
		http.StatusNotFound, "NoSuchHealthCheckSource", "No health check source exists with the specified ID.",
	}
)
