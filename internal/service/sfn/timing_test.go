package sfn

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/sivchari/kumo/internal/service"
)

// queueStub stands in for SQS and reports the task token each message carries.
type queueStub chan string

func (q queueStub) RoundTrip(req *http.Request) (*http.Response, error) {
	var message struct{ MessageBody string }
	if err := json.NewDecoder(req.Body).Decode(&message); err != nil {
		return nil, fmt.Errorf("decode message: %w", err)
	}

	q <- message.MessageBody

	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{}`))}, nil
}

// taskTimeoutCase is a task nobody completes.
type taskTimeoutCase struct {
	name      string
	queued    bool
	fields    string
	beats     []time.Duration
	wantFail  time.Duration
	wantError string // States.Timeout when empty
}

func TestTaskTimeouts(t *testing.T) {
	t.Parallel()

	tests := []taskTimeoutCase{
		{name: "TimeoutSeconds", fields: `"TimeoutSeconds": 5,`, wantFail: 5 * time.Second},
		{name: "TimeoutSecondsPath", fields: `"TimeoutSecondsPath": "$.limit",`, wantFail: 7 * time.Second},
		{
			name: "HeartbeatSeconds", fields: `"HeartbeatSeconds": 10,`,
			wantFail: 10 * time.Second, wantError: errorStatesHeartbeatTimeout,
		},
		{
			name: "each heartbeat restarts HeartbeatSeconds", fields: `"HeartbeatSeconds": 10,`,
			beats:    []time.Duration{8 * time.Second, 8 * time.Second},
			wantFail: 26 * time.Second, wantError: errorStatesHeartbeatTimeout,
		},
		{name: "callback task", queued: true, fields: `"TimeoutSeconds": 5,`, wantFail: 5 * time.Second},
		{
			name: "HeartbeatSecondsPath", fields: `"HeartbeatSecondsPath": "$.limit",`,
			wantFail: 7 * time.Second, wantError: errorStatesHeartbeatTimeout,
		},
		{
			name:     "States.Timeout retries a missed heartbeat",
			fields:   `"HeartbeatSeconds": 5, "Retry": [{"ErrorEquals": ["States.Timeout"], "MaxAttempts": 1}],`,
			wantFail: 11 * time.Second, wantError: errorStatesHeartbeatTimeout,
		},
		{
			name:     "States.TaskFailed does not retry a timeout",
			fields:   `"TimeoutSeconds": 5, "Retry": [{"ErrorEquals": ["States.TaskFailed"]}],`,
			wantFail: 5 * time.Second,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			synctest.Test(t, func(t *testing.T) {
				runTaskTimeoutCase(t, &tt)
			})
		})
	}
}

// runTaskTimeoutCase checks when the task fails and that its token is closed.
func runTaskTimeoutCase(t *testing.T, tt *taskTimeoutCase) {
	t.Helper()

	ctx := context.Background()
	store, activityArn := newActivityTestStore(t)
	queue := make(queueStub, 1)
	definition := activityTaskDefinition(activityArn, tt.fields)

	if tt.queued {
		store.engine.client = &http.Client{Transport: queue}
		definition = singleStateDefinition(fmt.Sprintf(`{"Type": "Task", %s "End": true,
			"Resource": "arn:aws:states:::sqs:sendMessage.waitForTaskToken",
			"Parameters": {"QueueUrl": "q", "MessageBody.$": "$$.Task.Token"}}`, tt.fields))
	}

	sm := createExecutionTestStateMachine(t, store, "timeout", definition)

	started, err := store.StartExecution(ctx, sm.StateMachineArn, "", `{"limit": 7}`, "")
	if err != nil {
		t.Fatalf("StartExecution: %v", err)
	}

	var token string
	if tt.queued {
		token = <-queue
	} else {
		token = pollActivityToken(t, store, activityArn)
	}

	for _, after := range tt.beats {
		time.Sleep(after)

		if err := store.SendTaskHeartbeat(ctx, token); err != nil {
			t.Fatalf("SendTaskHeartbeat: %v", err)
		}
	}

	exec := awaitExecutionTerminal(t, store, started.ExecutionArn)
	wantError := cmp.Or(tt.wantError, errorStatesTimeout)

	if exec.Status != ExecutionStatusFailed || exec.Error != wantError {
		t.Fatalf("got %s %q (%s), want FAILED %s", exec.Status, exec.Error, exec.Cause, wantError)
	}

	if got := executionElapsed(t, exec); got != tt.wantFail {
		t.Errorf("failed after %v, want %v", got, tt.wantFail)
	}

	assertTokenClosed(t, store, token)
}

// retryCase is a task that fails with errors, one per attempt.
type retryCase struct {
	name   string
	retry  string
	errors []string
	delays []time.Duration
}

// delays are the waits before each retry; the last failure is not retried.
var retryCases = []retryCase{
	{
		name: "spec defaults", retry: `{"ErrorEquals": ["States.ALL"]}`,
		errors: []string{"E", "E", "E", "E"}, delays: []time.Duration{time.Second, 2 * time.Second, 4 * time.Second},
	},
	{
		name: "IntervalSeconds, BackoffRate and MaxDelaySeconds",
		retry: `{"ErrorEquals": ["E"], "IntervalSeconds": 2, "BackoffRate": 1.5,
			"MaxAttempts": 4, "MaxDelaySeconds": 4}`,
		errors: []string{"E", "E", "E", "E", "E"},
		delays: []time.Duration{2 * time.Second, 3 * time.Second, 4 * time.Second, 4 * time.Second},
	},
	{
		name: "each retrier counts its own attempts",
		retry: `{"ErrorEquals": ["A"], "MaxAttempts": 1},
			{"ErrorEquals": ["B"], "IntervalSeconds": 5, "MaxAttempts": 1}`,
		errors: []string{"A", "B", "A"}, delays: []time.Duration{time.Second, 5 * time.Second},
	},
	{name: "ErrorEquals does not match", retry: `{"ErrorEquals": ["A"]}`, errors: []string{"B"}},
	{
		name: "States.TaskFailed matches any error name", retry: `{"ErrorEquals": ["States.TaskFailed"], "MaxAttempts": 1}`,
		errors: []string{"Lambda.Unknown", "Lambda.Unknown"}, delays: []time.Duration{time.Second},
	},
}

func TestRetrySchedule(t *testing.T) {
	t.Parallel()

	for _, tt := range retryCases {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			synctest.Test(t, func(t *testing.T) {
				runRetryCase(t, &tt)
			})
		})
	}
}

// $$.State.RetryCount counts the retries that led to the attempt.
func TestRunWithRetry_ContextRetryCount(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		var state stateDefinition
		if err := json.Unmarshal([]byte(`{"Retry": [{"ErrorEquals": ["States.ALL"], "MaxAttempts": 2}]}`), &state); err != nil {
			t.Fatal(err)
		}

		ctx := withContextObject(t.Context(), contextWith(nil, contextState, stateContext("S", time.Now(), 0)))

		var counts []any

		_, err := newExecutionEngine("").runWithRetry(ctx, &state, func(ctx context.Context) (string, error) {
			count, err := resolveAnyJSONPath("$.State.RetryCount", contextObjectFrom(ctx))
			if err != nil {
				return "", err
			}

			counts = append(counts, count)

			return "", &failStateError{errorName: "Boom"}
		})
		if err == nil || !slices.Equal(counts, []any{0, 1, 2}) {
			t.Errorf("attempts saw RetryCount %v, %v, want 0, 1, 2 and the failure", counts, err)
		}
	})
}

// runRetryCase checks when each attempt is scheduled.
func runRetryCase(t *testing.T, tt *retryCase) {
	t.Helper()

	store, activityArn := newActivityTestStore(t)
	started := startBubbleExecution(t, store, activityTaskDefinition(activityArn, fmt.Sprintf(`"Retry": [%s],`, tt.retry)))
	start := time.Now()

	var want time.Duration

	for attempt, name := range tt.errors {
		if attempt > 0 {
			want += tt.delays[attempt-1]
		}

		token := pollActivityToken(t, store, activityArn)

		if got := time.Since(start); got != want {
			t.Fatalf("attempt %d scheduled at %v, want %v", attempt+1, got, want)
		}

		if err := store.SendTaskFailure(context.Background(), token, name, "boom"); err != nil {
			t.Fatalf("SendTaskFailure: %v", err)
		}
	}

	exec := awaitExecutionTerminal(t, store, started.ExecutionArn)
	last := tt.errors[len(tt.errors)-1]

	if exec.Error != last || executionElapsed(t, exec) != want {
		t.Errorf("got %q after %v, want %q after %v", exec.Error, executionElapsed(t, exec), last, want)
	}
}

func TestExecutionTimeLimits(t *testing.T) {
	t.Parallel()

	// A Map that tolerates every item failing, around the Wait.
	const tolerated = `"StartAt": "P", "States": {
		"P": {"Type": "Pass", "Result": [1], "Next": "M"},
		"M": {"Type": "Map", "ToleratedFailurePercentage": 100, "End": true, "ItemProcessor": {
			"ProcessorConfig": {"Mode": "DISTRIBUTED", "ExecutionType": "STANDARD"}, "StartAt": "I",
			"States": {"I": {"Type": "Wait", "Seconds": 10, "End": true}}}}}`

	tests := []struct {
		name      string
		timeout   string
		wait      time.Duration
		states    string // instead of the Wait
		want      ExecutionStatus
		wantError string
		wantAfter time.Duration
	}{
		{
			name: "a tolerated Map does not swallow TimeoutSeconds", timeout: `"TimeoutSeconds": 1,`, states: tolerated,
			want: ExecutionStatusTimedOut, wantAfter: time.Second,
		},
		{
			name: "just under the cap", wait: executionTimeoutCap - time.Second,
			want: ExecutionStatusSucceeded, wantAfter: executionTimeoutCap - time.Second,
		},
		{
			name: "beyond the cap", wait: 10 * time.Minute,
			want: ExecutionStatusFailed, wantError: errorStatesRuntime, wantAfter: executionTimeoutCap,
		},
		{
			name: "TimeoutSeconds above the cap", timeout: `"TimeoutSeconds": 3600,`, wait: 10 * time.Minute,
			want: ExecutionStatusFailed, wantError: errorStatesRuntime, wantAfter: executionTimeoutCap,
		},
		{
			name: "TimeoutSeconds below the cap", timeout: `"TimeoutSeconds": 60,`, wait: 10 * time.Minute,
			want: ExecutionStatusTimedOut, wantAfter: time.Minute,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			synctest.Test(t, func(t *testing.T) {
				store := NewMemoryStorage()
				states := cmp.Or(tt.states, fmt.Sprintf(
					`"StartAt": "W", "States": {"W": {"Type": "Wait", "Seconds": %d, "End": true}}`, tt.wait/time.Second))
				started := startBubbleExecution(t, store, "{"+tt.timeout+states+"}")

				exec := awaitExecutionTerminal(t, store, started.ExecutionArn)
				if exec.Status != tt.want || exec.Error != tt.wantError || executionElapsed(t, exec) != tt.wantAfter {
					t.Errorf("got %s %q after %v, want %s %q after %v",
						exec.Status, exec.Error, executionElapsed(t, exec), tt.want, tt.wantError, tt.wantAfter)
				}
			})
		})
	}
}

// A worker is not handed the task of an execution that no longer waits for it.
func TestGetActivityTask_AbandonedTask(t *testing.T) {
	t.Parallel()

	for name, abandon := range map[string]func(t *testing.T, store *MemoryStorage, executionArn string){
		"stopped execution": func(t *testing.T, store *MemoryStorage, executionArn string) {
			t.Helper()

			if _, err := store.StopExecution(context.Background(), executionArn, "", ""); err != nil {
				t.Fatalf("StopExecution: %v", err)
			}
		},
		"missed heartbeat": func(t *testing.T, store *MemoryStorage, executionArn string) {
			t.Helper()

			awaitExecutionTerminal(t, store, executionArn)
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			synctest.Test(t, func(t *testing.T) {
				store, activityArn := newActivityTestStore(t)
				sm := createExecutionTestStateMachine(t, store, "abandoned",
					activityTaskDefinition(activityArn, `"HeartbeatSeconds": 5,`))
				start := func(input string) string {
					started, err := store.StartExecution(context.Background(), sm.StateMachineArn, "", input, "")
					if err != nil {
						t.Fatalf("StartExecution: %v", err)
					}

					synctest.Wait()

					return started.ExecutionArn
				}

				abandon(t, store, start(`{"n": 1}`))
				start(`{"n": 2}`)

				_, input, err := store.GetActivityTask(context.Background(), activityArn, "")
				if err != nil || input != `{"n": 2}` {
					t.Errorf("got the task %q, %v, want the second execution's", input, err)
				}
			})
		})
	}
}

// A poll with no task waits 60 seconds as on AWS, unless the server stops.
func TestGetActivityTask_EmptyPoll(t *testing.T) {
	t.Parallel()

	for name, tt := range map[string]struct{ stopAfter, want time.Duration }{
		"no task":      {stopAfter: time.Hour, want: time.Minute},
		"server stops": {stopAfter: time.Second, want: time.Second},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			synctest.Test(t, func(t *testing.T) {
				store := NewMemoryStorage()

				activity, err := store.CreateActivity(t.Context(), "idle", nil)
				if err != nil {
					t.Fatalf("CreateActivity: %v", err)
				}

				stop, cancel := context.WithTimeout(t.Context(), tt.stopAfter)
				defer cancel()

				start := time.Now()

				token, _, err := store.GetActivityTask(service.WithStop(t.Context(), stop), activity.ActivityArn, "")
				if err != nil || token != "" || time.Since(start) != tt.want {
					t.Errorf("got %q, %v after %v, want no task after %v", token, err, time.Since(start), tt.want)
				}
			})
		})
	}
}
