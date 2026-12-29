package sns

import (
	"encoding/json"
	"time"
)

// The bounds of a healthyRetryPolicy, and the delay SNS gives a target that a
// policy leaves out.
const (
	maxPolicyRetries = 100
	maxPolicyDelay   = 3600
	defaultDelay     = 20

	// maxShortWaitDoublings keeps the doubling of the short wait in range.
	maxShortWaitDoublings = 8
)

// healthyRetryPolicy is how often a failed POST is retried, and how long each
// retry waits, as a DeliveryPolicy words it. The delays are in seconds.
// See https://docs.aws.amazon.com/sns/latest/dg/sns-message-delivery-retries.html
type healthyRetryPolicy struct {
	MinDelayTarget     *int `json:"minDelayTarget"`
	MaxDelayTarget     *int `json:"maxDelayTarget"`
	NumRetries         *int `json:"numRetries"`
	NumNoDelayRetries  int  `json:"numNoDelayRetries"`
	NumMinDelayRetries int  `json:"numMinDelayRetries"`
	NumMaxDelayRetries int  `json:"numMaxDelayRetries"`
}

// effectiveRetryPolicy returns the policy of a subscription's deliveries: the
// one of its DeliveryPolicy, or else the default of its topic's, which applies
// alone when the topic disables overrides. The result is nil when neither has
// one.
func effectiveRetryPolicy(subscriptionPolicy, topicPolicy string) *healthyRetryPolicy {
	// A document that does not parse states no policy.
	var own struct {
		HealthyRetryPolicy *healthyRetryPolicy `json:"healthyRetryPolicy"`
	}

	_ = json.Unmarshal([]byte(subscriptionPolicy), &own)

	var topic struct {
		HTTP struct {
			DefaultHealthyRetryPolicy    *healthyRetryPolicy `json:"defaultHealthyRetryPolicy"`
			DisableSubscriptionOverrides bool                `json:"disableSubscriptionOverrides"`
		} `json:"http"`
	}

	_ = json.Unmarshal([]byte(topicPolicy), &topic)

	if own.HealthyRetryPolicy == nil || topic.HTTP.DisableSubscriptionOverrides {
		return topic.HTTP.DefaultHealthyRetryPolicy
	}

	return own.HealthyRetryPolicy
}

// retries returns the number of retries the policy asks for, or fallback.
func (p *healthyRetryPolicy) retries(fallback int) int {
	if p == nil || p.NumRetries == nil {
		return fallback
	}

	return min(max(*p.NumRetries, 0), maxPolicyRetries)
}

// wait returns how long to wait before retry number n, counted from 0.
//
// A policy that states no delay target gets short waits that double from base:
// the 20 seconds SNS would wait only slow a local test. One that states a
// target is followed, with the backoff phase rising linearly whatever its
// backoffFunction, since SNS does not publish the curves.
func (p *healthyRetryPolicy) wait(n, retries int, base time.Duration) time.Duration {
	if p == nil || (p.MinDelayTarget == nil && p.MaxDelayTarget == nil) {
		return min(base<<min(n, maxShortWaitDoublings), defaultDelay*time.Second)
	}

	seconds := func(target *int) time.Duration {
		if target == nil {
			return defaultDelay * time.Second
		}

		return time.Duration(min(max(*target, 0), maxPolicyDelay)) * time.Second
	}
	least, most := seconds(p.MinDelayTarget), seconds(p.MaxDelayTarget)
	backoffStart := p.NumNoDelayRetries + p.NumMinDelayRetries
	backoff := retries - backoffStart - p.NumMaxDelayRetries

	switch {
	case n < p.NumNoDelayRetries:
		return 0
	case n >= retries-p.NumMaxDelayRetries:
		return most
	case n < backoffStart || backoff <= 1:
		return least
	}

	return least + (most-least)*time.Duration(n-backoffStart)/time.Duration(backoff-1)
}
