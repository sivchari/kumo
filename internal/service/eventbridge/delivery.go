package eventbridge

import (
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Error codes EventBridge reports in the ERROR_CODE attribute of a dead-letter
// message.
const (
	ErrorCodeNoResource       = "NO_RESOURCE"
	ErrorCodeInvalidParameter = "INVALID_PARAMETER"

	errorCodeNoPermissions     = "NO_PERMISSIONS"
	errorCodeThrottling        = "THROTTLING"
	errorCodeTimeout           = "TIMEOUT"
	errorCodeConnectionFailure = "CONNECTION_FAILURE"
	errorCodeErrorFromTarget   = "ERROR_FROM_TARGET"
	errorCodeInternalError     = "INTERNAL_ERROR"
)

// Values of the EXHAUSTED_RETRY_CONDITION attribute of a dead-letter message.
const (
	conditionMaximumRetryAttempts = "MaximumRetryAttempts"
	conditionMaximumEventAge      = "MaximumEventAgeInSeconds"
)

// Retry limits of a target that has no RetryPolicy, as EventBridge documents
// them.
const (
	defaultMaximumRetryAttempts = 185
	defaultMaximumEventAge      = 24 * time.Hour
)

// Delays between attempts. EventBridge backs off over up to 24 hours; kumo
// compresses the waits so that even 185 retries end within about ten seconds,
// while the number of attempts stays the one the retry policy asks for.
const (
	retryBaseDelay = 10 * time.Millisecond
	retryMaxDelay  = 50 * time.Millisecond
)

// maxErrorBodyBytes bounds how much of a refused request's reply is read.
const maxErrorBodyBytes = 4096

// SQS message attribute data types.
const (
	attributeTypeString = "String"
	attributeTypeNumber = "Number"
)

// DeliveryError is a failed delivery to a rule target, classified the way
// EventBridge reports it. An error that is not a DeliveryError is treated as a
// retryable INTERNAL_ERROR.
type DeliveryError struct {
	Code    string
	Message string
	// Retryable is false for failures that no retry can fix, such as a
	// missing target or missing permission.
	Retryable bool
	// RetryAfter is the least time the target asked to be left alone before
	// the next attempt.
	RetryAfter time.Duration
}

// Error implements the error interface.
func (e *DeliveryError) Error() string {
	return e.Code + ": " + e.Message
}

// delivery is one event on its way to one rule target.
type delivery struct {
	ruleARN string
	target  *Target
	// event is the matched event before any input transformation; it is the
	// body of the dead-letter message.
	event []byte
	// dest is the API destination the target names, or nil.
	dest *APIDestination
	send func() error
	// check, when set, reports why the event should no longer be sent.
	check func() error
}

// limits returns what bounds the attempts of d: the key that its concurrency
// share and rate limit are counted under, and the rate limit, zero for none.
func (d *delivery) limits() (string, int32) {
	if d.dest == nil {
		return d.target.Arn, 0
	}

	rate := d.dest.InvocationRateLimitPerSecond
	if rate <= 0 {
		rate = defaultInvocationRate
	}

	return d.dest.Arn, rate
}

// deliver sends an event to its target, retrying as the target's RetryPolicy
// allows, and moves it to the dead-letter queue when delivery fails for good.
func (s *MemoryStorage) deliver(d *delivery) {
	maxRetries, maxAge := retryLimits(d.target.RetryPolicy)
	start := time.Now()

	key, rate := d.limits()

	// API destinations have slots of their own: endpoints that hang must not
	// hold up the AWS service targets.
	slots := s.throttle
	if d.dest != nil {
		slots = s.destinationThrottle
	}

	check := untilExpired(d.check, start.Add(maxAge))
	// What an event that expires before its first attempt is reported with.
	failure := &DeliveryError{Code: errorCodeThrottling, Message: "event expired while waiting to be sent"}

	for retries := 0; ; retries++ {
		err := s.attempt(slots, key, rate, check, d.send)
		if err == nil || errors.Is(err, errDeliveryAbandoned) || s.deliveryCtx.Err() != nil {
			return
		}

		if errors.Is(err, errEventExpired) {
			// The attempt that expired was not made, so it is not a retry.
			s.deadLetter(d, failure, conditionMaximumEventAge, max(retries-1, 0))

			return
		}

		failure = asDeliveryError(err)
		// The longer of the backoff and the target's Retry-After applies.
		delay := max(retryDelay(retries), failure.RetryAfter)

		condition, retry := nextAttempt(failure, retries, maxRetries, time.Since(start)+delay, maxAge)
		if !retry {
			s.deadLetter(d, failure, condition, retries)

			return
		}

		if !s.awaitRetry(delay) {
			return
		}
	}
}

// awaitRetry waits delay before a retry, and reports false, without waiting it
// out, once retries stop.
func (s *MemoryStorage) awaitRetry(delay time.Duration) bool {
	stopped, cancel := follow(s.retryCtx)
	defer cancel()

	select {
	case <-stopped.Done():
		return false
	case <-time.After(delay):
		return true
	}
}

// attempt sends once while holding a delivery slot of target, so that waiting
// for a retry holds none. Nothing is sent when the storage is closing or check
// rejects the delivery.
func (s *MemoryStorage) attempt(slots *throttle, target string, rate int32, check, send func() error) error {
	ctx, cancel := follow(s.deliveryCtx)
	defer cancel()

	release, err := slots.acquire(ctx, target, rate, check)
	if err != nil {
		return err
	}

	defer release()

	return send()
}

// nextAttempt reports whether a failed delivery is retried and, when retries
// ran out, which limit of the retry policy was reached.
func nextAttempt(failure *DeliveryError, retries, maxRetries int, age, maxAge time.Duration) (string, bool) {
	switch {
	case !failure.Retryable:
		return "", false
	case retries >= maxRetries:
		return conditionMaximumRetryAttempts, false
	case age > maxAge:
		return conditionMaximumEventAge, false
	default:
		return "", true
	}
}

// retryLimits returns the retry count and event age a retry policy allows.
func retryLimits(policy *RetryPolicy) (int, time.Duration) {
	retries, age := defaultMaximumRetryAttempts, defaultMaximumEventAge

	if policy == nil {
		return retries, age
	}

	if policy.MaximumRetryAttempts != nil {
		retries = int(*policy.MaximumRetryAttempts)
	}

	if policy.MaximumEventAgeInSeconds != nil {
		age = time.Duration(*policy.MaximumEventAgeInSeconds) * time.Second
	}

	return retries, age
}

// retryDelay returns the exponential backoff before the retry that follows the
// given number of retries.
func retryDelay(retries int) time.Duration {
	delay := retryBaseDelay
	for i := 0; i < retries && delay < retryMaxDelay; i++ {
		delay *= 2
	}

	return min(delay, retryMaxDelay)
}

// deadLetter sends an undeliverable event to the target's dead-letter queue,
// or drops it when the target has none. An empty condition means the event was
// not retried to exhaustion, so EXHAUSTED_RETRY_CONDITION is left out.
func (s *MemoryStorage) deadLetter(d *delivery, failure *DeliveryError, condition string, retries int) {
	s.logger.Error("failed to deliver event to target",
		"target", d.target.Arn,
		"errorCode", failure.Code,
		"error", failure.Message,
		"retryAttempts", retries,
	)

	config := d.target.DeadLetterConfig
	if config == nil || config.Arn == "" || d.event == nil {
		return
	}

	attributes := map[string]any{
		"RULE_ARN":       messageAttribute(attributeTypeString, d.ruleARN),
		"TARGET_ARN":     messageAttribute(attributeTypeString, d.target.Arn),
		"ERROR_CODE":     messageAttribute(attributeTypeString, failure.Code),
		"ERROR_MESSAGE":  messageAttribute(attributeTypeString, failure.Message),
		"RETRY_ATTEMPTS": messageAttribute(attributeTypeNumber, strconv.Itoa(retries)),
	}
	if condition != "" {
		attributes["EXHAUSTED_RETRY_CONDITION"] = messageAttribute(attributeTypeString, condition)
	}

	err := s.attempt(s.throttle, config.Arn, 0, nil, func() error {
		return s.sendToSQS(config.Arn, string(d.event), "", attributes)
	})
	if err != nil {
		s.logger.Error("failed to send event to dead-letter queue", "queue", config.Arn, "error", err)
	}
}

// messageAttribute returns an SQS message attribute of the JSON protocol.
func messageAttribute(dataType, value string) map[string]string {
	return map[string]string{"DataType": dataType, "StringValue": value}
}

// asDeliveryError classifies an error returned by a target.
func asDeliveryError(err error) *DeliveryError {
	var failure *DeliveryError
	if errors.As(err, &failure) {
		return failure
	}

	return &DeliveryError{Code: errorCodeInternalError, Message: err.Error(), Retryable: true}
}

// replyError returns the failure classify builds when the target's reply
// refuses a delivery, and nil otherwise. The caller closes the body.
func replyError(resp *http.Response, classify func(status int, body []byte) *DeliveryError) error {
	// A redirect that was not followed delivered nothing.
	if resp.StatusCode < http.StatusMultipleChoices {
		return nil
	}

	body, _ := io.ReadAll(io.LimitReader(resp.Body, maxErrorBodyBytes))

	return classify(resp.StatusCode, body)
}

// transportError classifies a request that got no reply. A failed DNS lookup
// is not retried.
func transportError(err error) *DeliveryError {
	var (
		dnsErr *net.DNSError
		netErr net.Error
	)

	switch {
	case errors.As(err, &dnsErr):
		return &DeliveryError{Code: errorCodeConnectionFailure, Message: err.Error()}
	case errors.As(err, &netErr) && netErr.Timeout():
		return &DeliveryError{Code: errorCodeTimeout, Message: err.Error(), Retryable: true}
	default:
		return &DeliveryError{Code: errorCodeConnectionFailure, Message: err.Error(), Retryable: true}
	}
}

// serviceFailure classifies the error reply of an AWS service target (SQS or
// Lambda).
func serviceFailure(status int, body []byte) *DeliveryError {
	var reply ErrorResponse

	_ = json.Unmarshal(body, &reply)

	failure := &DeliveryError{Code: ErrorCodeInvalidParameter, Message: reply.Message}
	if failure.Message == "" {
		failure.Message = http.StatusText(status)
	}

	switch {
	case status == http.StatusNotFound || strings.HasSuffix(reply.Type, "NonExistentQueue"):
		failure.Code = ErrorCodeNoResource
	case status == http.StatusForbidden:
		failure.Code = errorCodeNoPermissions
	case status == http.StatusTooManyRequests:
		failure.Code, failure.Retryable = errorCodeThrottling, true
	case status >= http.StatusInternalServerError:
		failure.Code, failure.Retryable = errorCodeInternalError, true
	}

	return failure
}

// apiDestinationReply returns the classifier of the error reply that carries
// header. A negative Retry-After ends the retries of the event.
func apiDestinationReply(header http.Header) func(int, []byte) *DeliveryError {
	return func(status int, body []byte) *DeliveryError {
		failure := apiDestinationFailure(status, body)

		if wait := retryAfter(header.Get("Retry-After"), time.Now()); wait < 0 {
			failure.Retryable = false
		} else {
			failure.RetryAfter = wait
		}

		return failure
	}
}

// retryAfter returns the wait a Retry-After value asks for: negative when the
// destination asks for no retry, and zero when the value says nothing.
func retryAfter(value string, now time.Time) time.Duration {
	if seconds, err := strconv.Atoi(value); err == nil {
		if seconds < 0 {
			return -1
		}

		// Any wait beyond the longest event age ends the delivery all the same,
		// and capping it there keeps the duration from overflowing.
		return time.Duration(min(seconds, int(defaultMaximumEventAge/time.Second)+1)) * time.Second
	}

	if date, err := http.ParseTime(value); err == nil {
		return max(date.Sub(now), 0)
	}

	return 0
}

// apiDestinationFailure classifies the error reply of an API destination,
// which EventBridge retries only for 401, 407, 409, 429 and 5xx.
func apiDestinationFailure(status int, _ []byte) *DeliveryError {
	failure := &DeliveryError{Code: errorCodeErrorFromTarget, Message: http.StatusText(status)}

	switch status {
	case http.StatusUnauthorized, http.StatusForbidden:
		failure.Code = errorCodeNoPermissions
	case http.StatusTooManyRequests:
		failure.Code = errorCodeThrottling
	}

	switch status {
	case http.StatusUnauthorized, http.StatusProxyAuthRequired, http.StatusConflict, http.StatusTooManyRequests:
		failure.Retryable = true
	default:
		failure.Retryable = status >= http.StatusInternalServerError
	}

	return failure
}
