package sfn

import (
	"context"
	"maps"
	"strings"
	"time"
)

// contextTimeLayout is the timestamp format of the Context object.
const contextTimeLayout = "2006-01-02T15:04:05.000Z07:00"

// The members of the Context object that are filled in as an execution goes.
const (
	contextState = "State"
	contextTask  = "Task"
)

// The Context object ($$) is never changed once built, so that the branches of
// a state can share it.
type contextObjectKey struct{}

func withContextObject(ctx context.Context, object map[string]any) context.Context {
	return context.WithValue(ctx, contextObjectKey{}, object)
}

// contextObjectFrom returns the Context object of the state being executed.
func contextObjectFrom(ctx context.Context) map[string]any {
	object, _ := ctx.Value(contextObjectKey{}).(map[string]any)

	return object
}

// contextWith returns a copy of object with member set to value.
func contextWith(object map[string]any, member string, value any) map[string]any {
	extended := maps.Clone(object)
	if extended == nil {
		extended = map[string]any{}
	}

	extended[member] = value

	return extended
}

// executionContextObject builds the members of the Context object that hold
// for a whole execution.
func executionContextObject(exec *Execution, sm *StateMachine) map[string]any {
	var input any
	// StartExecution has checked that the input is JSON.
	_ = decodeJSON([]byte(exec.Input), &input)

	return map[string]any{
		"Execution": map[string]any{
			"Id":           exec.ExecutionArn,
			fieldInput:     input,
			fieldName:      exec.Name,
			"RoleArn":      sm.RoleArn,
			"StartTime":    exec.StartDate.UTC().Format(contextTimeLayout),
			"RedriveCount": exec.RedriveCount,
		},
		"StateMachine": map[string]any{"Id": sm.StateMachineArn, fieldName: sm.Name},
	}
}

// stateContext describes the state being entered.
func stateContext(name string, entered time.Time, retryCount int) map[string]any {
	return map[string]any{
		fieldName:     name,
		"EnteredTime": entered.UTC().Format(contextTimeLayout),
		"RetryCount":  retryCount,
	}
}

// withRetryCount returns ctx for an attempt that follows retries retries.
func withRetryCount(ctx context.Context, retries int) context.Context {
	object := contextObjectFrom(ctx)

	state, ok := object[contextState].(map[string]any)
	if !ok {
		return ctx
	}

	return withContextObject(ctx, contextWith(object, contextState, contextWith(state, "RetryCount", retries)))
}

// pathScope is what the paths of a state refer to: "$" the data at hand and
// "$$" the Context object.
type pathScope struct {
	data   any
	object map[string]any
}

// selectScope returns the path and the value it applies to.
func selectScope(path string, data any) (string, any) {
	scope, ok := data.(pathScope)
	if !ok {
		return path, data
	}

	if strings.HasPrefix(path, "$$") {
		return path[1:], scope.object
	}

	return path, scope.data
}
