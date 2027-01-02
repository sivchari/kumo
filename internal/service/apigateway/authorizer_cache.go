package apigateway

import "time"

const (
	// defaultAuthorizerResultTTL is the TTL AWS applies when
	// authorizerResultTtlInSeconds is not set; 0 disables caching entirely.
	defaultAuthorizerResultTTL int32 = 300
	// maxAuthorizerResultTTL is the largest TTL AWS accepts (one hour).
	maxAuthorizerResultTTL int32 = 3600
)

// cacheTTL returns how long this authorizer's results stay cached. Zero means
// caching is disabled and every request invokes the function.
func (a *Authorizer) cacheTTL() time.Duration {
	return time.Duration(a.AuthorizerResultTTLInSeconds) * time.Second
}
