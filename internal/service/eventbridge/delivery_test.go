package eventbridge

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

var errTargetDown = errors.New("target is down")

func int32Ptr(n int32) *int32 { return &n }

func TestDeliver_Attempts(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		policy *RetryPolicy
		// failures is how many attempts fail before one succeeds; negative
		// means every attempt fails.
		failures int
		err      error
		want     int
	}{
		{name: "success", failures: 0, want: 1},
		{name: "recovers", failures: 2, err: errTargetDown, want: 3},
		{name: "default policy", failures: -1, err: errTargetDown, want: defaultMaximumRetryAttempts + 1},
		{name: "limited retries", policy: &RetryPolicy{MaximumRetryAttempts: int32Ptr(3)}, failures: -1, err: errTargetDown, want: 4},
		{name: "no retries", policy: &RetryPolicy{MaximumRetryAttempts: int32Ptr(0)}, failures: -1, err: errTargetDown, want: 1},
		{name: "not retryable", failures: -1, err: &DeliveryError{Code: ErrorCodeNoResource}, want: 1},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			synctest.Test(t, func(t *testing.T) {
				s := NewMemoryStorage()
				attempts := 0

				s.deliver(&delivery{
					target: &Target{Arn: testSNSTopicARN, RetryPolicy: tt.policy},
					send: func() error {
						attempts++
						if tt.failures >= 0 && attempts > tt.failures {
							return nil
						}

						return tt.err
					},
				})

				if attempts != tt.want {
					t.Errorf("attempts = %d, want %d", attempts, tt.want)
				}
			})
		})
	}
}

func TestDeliver_StopsWhenStorageCloses(t *testing.T) {
	t.Parallel()

	s := NewMemoryStorage()
	attempts := 0

	s.deliver(&delivery{
		target: &Target{Arn: testSNSTopicARN},
		send: func() error {
			attempts++

			if err := s.Close(); err != nil {
				t.Errorf("Close: %v", err)
			}

			return errTargetDown
		},
	})

	if attempts != 1 {
		t.Errorf("attempts = %d, want 1", attempts)
	}
}

func TestDeliver_GivesUpOnAHangingDestination(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		var logged strings.Builder

		s := NewMemoryStorage()
		s.logger = slog.New(slog.NewTextHandler(&logged, nil))
		s.destinationClient.Transport = roundTripFunc(func(req *http.Request) (*http.Response, error) {
			<-req.Context().Done()

			return nil, req.Context().Err()
		})

		attempts := int32(0)
		putDestinationRule(t, s, "hang", "http://endpoint.test/hang", 0, &RetryPolicy{MaximumRetryAttempts: &attempts})

		start := time.Now()

		putManyEvents(t, s, "hang", 1)
		s.deliveries.Wait()

		if waited := time.Since(start); waited != deliveryTimeout {
			t.Errorf("attempt ended after %s, want %s", waited, deliveryTimeout)
		}

		if want := "errorCode=" + errorCodeTimeout; !strings.Contains(logged.String(), want) {
			t.Errorf("log = %q, want %q in it", logged.String(), want)
		}
	})
}

func TestNextAttempt(t *testing.T) {
	t.Parallel()

	retryable := &DeliveryError{Retryable: true}

	tests := []struct {
		name      string
		failure   *DeliveryError
		retries   int
		age       time.Duration
		condition string
		retry     bool
	}{
		{name: "within limits", failure: retryable, retries: 1, age: time.Second, retry: true},
		{name: "attempts exhausted", failure: retryable, retries: 2, age: time.Second, condition: conditionMaximumRetryAttempts},
		{name: "event too old", failure: retryable, retries: 1, age: 2 * time.Minute, condition: conditionMaximumEventAge},
		{name: "not retryable", failure: &DeliveryError{}, retries: 0, age: time.Second},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			condition, retry := nextAttempt(tt.failure, tt.retries, 2, tt.age, time.Minute)
			if condition != tt.condition || retry != tt.retry {
				t.Errorf("nextAttempt = (%q, %v), want (%q, %v)", condition, retry, tt.condition, tt.retry)
			}
		})
	}
}

func TestRetryAfter(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, time.January, 2, 15, 4, 5, 0, time.UTC)

	tests := []struct {
		name  string
		value string
		want  time.Duration
	}{
		{name: "absent", value: "", want: 0},
		{name: "seconds", value: "30", want: 30 * time.Second},
		{name: "negative", value: "-5", want: -1},
		{name: "longer than any event age", value: "9223372036854775807", want: defaultMaximumEventAge + time.Second},
		{name: "date", value: now.Add(time.Minute).Format(http.TimeFormat), want: time.Minute},
		{name: "date in the past", value: now.Add(-time.Minute).Format(http.TimeFormat), want: 0},
		{name: "unreadable", value: "soon", want: 0},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := retryAfter(tt.value, now); got != tt.want {
				t.Errorf("retryAfter(%q) = %s, want %s", tt.value, got, tt.want)
			}
		})
	}
}

func TestRetryDelay(t *testing.T) {
	t.Parallel()

	tests := []struct {
		retries int
		want    time.Duration
	}{
		{retries: 0, want: retryBaseDelay},
		{retries: 1, want: 2 * retryBaseDelay},
		{retries: 3, want: retryMaxDelay},
		{retries: defaultMaximumRetryAttempts, want: retryMaxDelay},
	}

	for _, tt := range tests {
		if got := retryDelay(tt.retries); got != tt.want {
			t.Errorf("retryDelay(%d) = %v, want %v", tt.retries, got, tt.want)
		}
	}
}

func TestDeliveryFailureClassification(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		got       *DeliveryError
		code      string
		retryable bool
	}{
		{name: "destination 400", got: apiDestinationFailure(http.StatusBadRequest, nil), code: errorCodeErrorFromTarget},
		{name: "destination 401", got: apiDestinationFailure(http.StatusUnauthorized, nil), code: errorCodeNoPermissions, retryable: true},
		{name: "destination 403", got: apiDestinationFailure(http.StatusForbidden, nil), code: errorCodeNoPermissions},
		{name: "destination 407", got: apiDestinationFailure(http.StatusProxyAuthRequired, nil), code: errorCodeErrorFromTarget, retryable: true},
		{name: "destination 409", got: apiDestinationFailure(http.StatusConflict, nil), code: errorCodeErrorFromTarget, retryable: true},
		{name: "destination 429", got: apiDestinationFailure(http.StatusTooManyRequests, nil), code: ErrorCodeThrottling, retryable: true},
		{name: "destination 503", got: apiDestinationFailure(http.StatusServiceUnavailable, nil), code: errorCodeErrorFromTarget, retryable: true},
		{name: "DNS failure", got: transportError(&net.DNSError{Err: "no such host"}), code: errorCodeConnectionFailure},
		{name: "timeout", got: transportError(context.DeadlineExceeded), code: errorCodeTimeout, retryable: true},
		{name: "refused", got: transportError(errTargetDown), code: errorCodeConnectionFailure, retryable: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if tt.got.Code != tt.code || tt.got.Retryable != tt.retryable {
				t.Errorf("failure = (%s, retryable %v), want (%s, retryable %v)", tt.got.Code, tt.got.Retryable, tt.code, tt.retryable)
			}

			if tt.got.Message == "" {
				t.Error("failure has no message, which SQS rejects as an attribute value")
			}
		})
	}
}
