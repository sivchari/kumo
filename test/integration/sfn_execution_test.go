//go:build integration

package integration

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/sfn"
	"github.com/sivchari/golden"
)

// sfnResult is what DescribeExecution tells about a finished execution.
type sfnResult struct {
	Status, Output, Error, Cause string
}

// createSFNStateMachine creates a state machine that lasts for the test.
func createSFNStateMachine(t *testing.T, client *sfn.Client, definition string) string {
	t.Helper()

	return createPagingStateMachine(t, client, uniqueName("sfn-exec"), definition)
}

func startSFNExecution(t *testing.T, client *sfn.Client, stateMachineArn, input string) string {
	t.Helper()

	out, err := client.StartExecution(t.Context(), &sfn.StartExecutionInput{
		StateMachineArn: aws.String(stateMachineArn), Input: aws.String(input),
	})
	if err != nil {
		t.Fatal(err)
	}

	return aws.ToString(out.ExecutionArn)
}

// awaitSFNResult waits for the execution to finish. Of the cause of an error that
// Step Functions names itself only its presence is kept: the wording is not part
// of the API.
func awaitSFNResult(t *testing.T, client *sfn.Client, executionArn string) sfnResult {
	t.Helper()

	out := waitForSFNExecutionTerminal(t, client, executionArn)

	if out.StartDate == nil || time.Since(*out.StartDate) > time.Minute || out.StopDate == nil {
		t.Errorf("execution dates: start %v, stop %v", out.StartDate, out.StopDate)
	}

	result := sfnResult{
		Status: string(out.Status), Output: aws.ToString(out.Output),
		Error: aws.ToString(out.Error), Cause: aws.ToString(out.Cause),
	}
	if strings.HasPrefix(result.Error, "States.") && result.Cause != "" {
		result.Cause = "(set)"
	}

	return result
}

func runSFN(t *testing.T, client *sfn.Client, definition, input string) sfnResult {
	t.Helper()

	arn := startSFNExecution(t, client, createSFNStateMachine(t, client, definition), input)

	return awaitSFNResult(t, client, arn)
}

const sfnChoiceDefinition = `{"StartAt": "C", "States": {
	"C": {"Type": "Choice", "InputPath": "$.c", "OutputPath": "$.d", "Choices": [
		{"Variable": "$.n", "NumericGreaterThan": 1, "Next": "First"},
		{"Variable": "$.n", "NumericGreaterThan": 0, "Next": "Second"}], "Default": "Other"},
	"First": {"Type": "Pass", "Result": "first", "ResultPath": "$.took", "End": true},
	"Second": {"Type": "Pass", "Result": "second", "ResultPath": "$.took", "End": true},
	"Other": {"Type": "Pass", "Result": "default", "ResultPath": "$.took", "End": true}}}`

// sfnStateCases run the state types that need no other service.
var sfnStateCases = []struct{ name, definition, input string }{
	{
		"Pass applies InputPath and Parameters, the next state OutputPath",
		`{"StartAt": "P", "States": {
			"P": {"Type": "Pass", "InputPath": "$.in", "Next": "Q",
				"Parameters": {"p": {"copied.$": "$.a", "static": 1, "nested": {"deep.$": "$.b"}}}},
			"Q": {"Type": "Pass", "OutputPath": "$.p", "End": true}}}`,
		`{"in": {"a": [1, 2], "b": "x"}, "dropped": true}`,
	},
	{
		"Pass places Result at ResultPath",
		`{"StartAt": "P", "States": {"P": {"Type": "Pass", "Result": {"ok": true}, "ResultPath": "$.x.y", "End": true}}}`,
		`{"x": {"keep": 1}, "z": 2}`,
	},
	{
		"null ResultPath keeps the input",
		`{"StartAt": "P", "States": {"P": {"Type": "Pass", "Result": "dropped", "ResultPath": null, "End": true}}}`,
		`{"k": 1}`,
	},
	{
		"null InputPath empties the input",
		`{"StartAt": "P", "States": {"P": {"Type": "Pass", "InputPath": null, "End": true}}}`,
		`{"k": 1}`,
	},
	{
		"a missing path fails the execution",
		`{"StartAt": "P", "States": {"P": {"Type": "Pass", "Parameters": {"v.$": "$.nope"}, "End": true}}}`,
		`{}`,
	},
	{"Choice takes the first matching rule", sfnChoiceDefinition, `{"c": {"n": 5, "d": {"v": 1}}}`},
	{"Choice falls back to Default", sfnChoiceDefinition, `{"c": {"n": 0, "d": {}}}`},
	{
		"Choice without a match or Default fails",
		`{"StartAt": "C", "States": {
			"C": {"Type": "Choice", "Choices": [{"Variable": "$.n", "NumericEquals": 1, "Next": "S"}]},
			"S": {"Type": "Succeed"}}}`,
		`{"n": 2}`,
	},
	{
		"Wait passes its OutputPath on and Succeed filters it",
		`{"StartAt": "W", "States": {
			"W": {"Type": "Wait", "Timestamp": "2000-01-01T00:00:00Z", "OutputPath": "$.v", "Next": "S"},
			"S": {"Type": "Succeed", "InputPath": "$.a", "OutputPath": "$.b"}}}`,
		`{"v": {"a": {"b": {"done": true}, "x": 1}}}`,
	},
	{
		"Fail reports Error and Cause",
		`{"StartAt": "F", "States": {"F": {"Type": "Fail", "Error": "Order.Rejected", "Cause": "no stock"}}}`,
		`{}`,
	},
	{
		"Parallel gives each branch the Parameters and keeps the branch order",
		`{"StartAt": "P", "States": {"P": {"Type": "Parallel", "Parameters": {"p.$": "$.k"},
			"ResultSelector": {"all.$": "$"}, "ResultPath": "$.r", "OutputPath": "$.r", "End": true, "Branches": [
				{"StartAt": "W", "States": {"W": {"Type": "Wait", "Seconds": 0, "Next": "One"},
					"One": {"Type": "Pass", "Result": 1, "End": true}}},
				{"StartAt": "Two", "States": {"Two": {"Type": "Pass", "End": true}}}]}}}`,
		`{"k": "v"}`,
	},
	{
		"a failing branch stops the others and is caught with its cause",
		`{"StartAt": "P", "States": {
			"P": {"Type": "Parallel", "Next": "R",
				"Catch": [{"ErrorEquals": ["States.ALL"], "ResultPath": "$.error", "Next": "R"}], "Branches": [
				{"StartAt": "F", "States": {"F": {"Type": "Fail", "Error": "Boom", "Cause": "no stock"}}},
				{"StartAt": "W", "States": {"W": {"Type": "Wait", "Seconds": 60, "End": true}}}]},
			"R": {"Type": "Choice", "Choices": [
				{"Variable": "$.error.Cause", "StringMatches": "*no stock*", "Next": "K"}], "Default": "L"},
			"K": {"Type": "Pass", "InputPath": "$.k", "End": true},
			"L": {"Type": "Fail", "Error": "Cause.Lost"}}}`,
		`{"k": 1}`,
	},
	{
		"Map applies ItemSelector to each item of ItemsPath",
		`{"StartAt": "M", "States": {"M": {"Type": "Map", "ItemsPath": "$.items", "ResultPath": "$.out", "End": true,
			"ItemSelector": {"v.$": "$$.Map.Item.Value", "i.$": "$$.Map.Item.Index", "k.$": "$.key"},
			"ItemProcessor": {"StartAt": "P", "States": {"P": {"Type": "Pass", "End": true}}}}}}`,
		`{"items": ["a", "b", "c"], "key": "K"}`,
	},
	{
		"Map runs the older Iterator over the whole input",
		`{"StartAt": "M", "States": {"M": {"Type": "Map", "End": true,
			"Iterator": {"StartAt": "P", "States": {"P": {"Type": "Pass", "End": true}}}}}}`,
		`[1, 2]`,
	},
	{
		"Retry and Catch do not handle States.Runtime",
		`{"StartAt": "M", "States": {
			"M": {"Type": "Map", "ItemSelector": {"v.$": "$.nope"}, "End": true,
				"ItemProcessor": {"StartAt": "P", "States": {"P": {"Type": "Pass", "End": true}}},
				"Retry": [{"ErrorEquals": ["States.ALL"], "MaxAttempts": 1}],
				"Catch": [{"ErrorEquals": ["States.ALL"], "Next": "S"}]},
			"S": {"Type": "Succeed"}}}`,
		`[1]`,
	},
	{
		"ResultPath adds to the raw input, not to what InputPath selected",
		`{"StartAt": "P", "States": {
			"P": {"Type": "Pass", "InputPath": "$.a", "Result": 1, "ResultPath": "$.pass", "Next": "Q"},
			"Q": {"Type": "Parallel", "InputPath": "$.a", "ResultPath": "$.parallel", "End": true, "Branches": [
				{"StartAt": "B", "States": {"B": {"Type": "Pass", "End": true}}}]}}}`,
		`{"a": {"b": 2}, "keep": 3}`,
	},
	{
		"Map takes the older Parameters for its ItemSelector",
		`{"StartAt": "M", "States": {"M": {"Type": "Map", "ItemsPath": "$.items", "End": true,
			"Parameters": {"v.$": "$$.Map.Item.Value", "k.$": "$.key"},
			"Iterator": {"StartAt": "P", "States": {"P": {"Type": "Pass", "End": true}}}}}}`,
		`{"items": [1, 2], "key": "K"}`,
	},
	{
		"Parameters are resolved inside arrays",
		`{"StartAt": "P", "States": {"P": {"Type": "Pass", "End": true,
			"Parameters": {"l": [{"a.$": "$.x"}, [{"b.$": "$.x"}], "s"]}}}}`,
		`{"x": 1}`,
	},
	{
		"States.Runtime inside a branch is not caught",
		`{"StartAt": "P", "States": {
			"P": {"Type": "Parallel", "End": true,
				"Catch": [{"ErrorEquals": ["States.ALL"], "Next": "S"}], "Branches": [
				{"StartAt": "B", "States": {"B": {"Type": "Pass", "InputPath": "$.nope", "End": true}}}]},
			"S": {"Type": "Succeed"}}}`,
		`{}`,
	},
	{
		"Choice reads an input that is not an object",
		`{"StartAt": "C", "States": {
			"C": {"Type": "Choice", "Choices": [{"Variable": "$", "NumericEquals": 7, "Next": "S"}]},
			"S": {"Type": "Succeed"}}}`,
		`7`,
	},
	{
		"large integers keep their digits",
		`{"StartAt": "C", "States": {
			"C": {"Type": "Choice", "Default": "F", "Choices": [
				{"Variable": "$.id", "NumericEquals": 9007199254740992, "Next": "F"},
				{"Variable": "$.id", "NumericEquals": 9007199254740993, "Next": "P"}]},
			"P": {"Type": "Pass", "Parameters": {"id.$": "$.id", "static": 12345678901234567890},
				"ResultPath": "$.out", "End": true},
			"F": {"Type": "Fail", "Error": "Number.Changed"}}}`,
		`{"id": 9007199254740993}`,
	},
	{
		"Paths select by bracket name, index, slice and wildcard",
		`{"StartAt": "P", "States": {"P": {"Type": "Pass", "End": true, "Parameters": {
			"name.$": "$['a b'].c", "dotted.$": "$.x.['d e']",
			"second.$": "$.list[1]", "last.$": "$.list[-1]", "tail.$": "$.list[1:]",
			"ids.$": "$.items[*].id", "flat.$": "$.nested[*][*]", "values.$": "$.x.*"}}}}`,
		`{"a b": {"c": 1}, "x": {"d e": 2}, "list": [10, 20, 30],
			"items": [{"id": "a"}, {}, {"id": "b"}], "nested": [[1, 2], [], [3]]}`,
	},
	{
		"ResultPath takes an index and a bracket name",
		`{"StartAt": "P", "States": {"P": {"Type": "Pass", "Result": true,
			"ResultPath": "$.items[1]['was seen']", "OutputPath": "$.items", "End": true}}}`,
		`{"items": [{"id": 1}, {"id": 2}]}`,
	},
	{
		"paths read the Context object",
		`{"StartAt": "C", "States": {
			"C": {"Type": "Choice", "Default": "F", "Choices": [
				{"Variable": "$$.State.Name", "StringEquals": "C", "Next": "M"}]},
			"M": {"Type": "Map", "ItemsPath": "$$.Execution.Input.list", "ResultPath": "$.items", "Next": "P",
				"ItemProcessor": {"StartAt": "I", "States": {"I": {"Type": "Pass", "End": true}}}},
			"P": {"Type": "Pass", "End": true, "Parameters": {
				"state.$": "$$.State.Name", "retries.$": "$$.State.RetryCount",
				"items.$": "$.items", "input.$": "$$.Execution.Input"}},
			"F": {"Type": "Fail", "Error": "Context.Missing"}}}`,
		`{"list": [1, 2]}`,
	},
	{
		"intrinsic functions build values",
		`{"StartAt": "P", "States": {"P": {"Type": "Pass", "End": true, "Parameters": {
			"format.$": "States.Format('\\'{}\\' has {} \\{items\\}', $.name, States.ArrayLength($.list))",
			"parsed.$": "States.StringToJson($.json)", "text.$": "States.JsonToString($.object)",
			"array.$": "States.Array('a', 1, null, true, $.name)",
			"partition.$": "States.ArrayPartition($.list, 2)", "contains.$": "States.ArrayContains($.list, 2.0)",
			"range.$": "States.ArrayRange(1, 9, 3)", "item.$": "States.ArrayGetItem($.list, 1)",
			"unique.$": "States.ArrayUnique($.list)",
			"encoded.$": "States.Base64Encode($.name)", "decoded.$": "States.Base64Decode('a3Vtbw==')",
			"hash.$": "States.Hash($.name, 'SHA-256')",
			"md5.$": "States.Hash($.name, 'MD5')", "sha1.$": "States.Hash($.name, 'SHA-1')",
			"merged.$": "States.JsonMerge($.object, States.StringToJson($.json), false)",
			"only.$": "States.MathRandom(5, 6)", "sum.$": "States.MathAdd(111, -1)",
			"split.$": "States.StringSplit('a.b+c', '.+')"}}}}`,
		`{"name": "kumo", "list": [1, 2, 3, 2], "json": "{\"n\": 20}", "object": {"<k>": 1, "n": 0}}`,
	},
	{
		"a failing intrinsic function can be caught",
		`{"StartAt": "M", "States": {
			"M": {"Type": "Map", "ItemsPath": "$.list", "End": true,
				"ItemSelector": {"x.$": "States.ArrayGetItem($.list, 5)"},
				"ItemProcessor": {"StartAt": "I", "States": {"I": {"Type": "Pass", "End": true}}},
				"Catch": [{"ErrorEquals": ["States.IntrinsicFailure"], "Next": "S"}]},
			"S": {"Type": "Pass", "Result": "caught", "End": true}}}`,
		`{"list": [1]}`,
	},
	{
		"Fail builds Error and Cause with intrinsic functions",
		`{"StartAt": "F", "States": {"F": {"Type": "Fail",
			"ErrorPath": "States.Format('Order.{}', $.kind)", "CausePath": "States.JsonToString($.detail)"}}}`,
		`{"kind": "Rejected", "detail": {"stock": 0}}`,
	},
	{
		"Fail takes ErrorPath and CausePath from its input",
		`{"StartAt": "F", "States": {"F": {"Type": "Fail", "ErrorPath": "$.name", "CausePath": "$.why"}}}`,
		`{"name": "Order.Rejected", "why": "no stock"}`,
	},
}

func TestSFN_States(t *testing.T) {
	client := newSFNClient(t)
	results := make(map[string]sfnResult, len(sfnStateCases))

	for _, tc := range sfnStateCases {
		results[tc.name] = runSFN(t, client, tc.definition, tc.input)
	}

	golden.New(t).Assert(t.Name(), results)
}

// sfnEchoFunction creates a Lambda function that answers {"got": <payload>}.
// A payload with a task token completes that task first, and a payload with
// Throw fails with that error document.
func sfnEchoFunction(t *testing.T, client *sfn.Client) string {
	t.Helper()

	echo := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)

		var payload struct {
			Token string
			Throw json.RawMessage
		}

		if json.Unmarshal(body, &payload) == nil && payload.Token != "" {
			_, err := client.SendTaskSuccess(context.Background(), &sfn.SendTaskSuccessInput{
				TaskToken: aws.String(payload.Token), Output: aws.String(`{"called":"back"}`),
			})
			if err != nil {
				t.Errorf("SendTaskSuccess: %v", err)
			}
		}

		if payload.Throw != nil {
			w.Header().Set("X-Amz-Function-Error", "Unhandled")
			_, _ = w.Write(payload.Throw)

			return
		}

		_, _ = fmt.Fprintf(w, `{"got":%s}`, body)
	}))
	t.Cleanup(echo.Close)

	name := uniqueName("sfn-echo")
	createLambdaWithEndpoint(t, name, echo.URL)

	return name
}

// sfnCaughtTask is a machine of one Task whose errors lead to "caught".
func sfnCaughtTask(fields string) string {
	return fmt.Sprintf(`{"StartAt": "T", "States": {
		"T": {"Type": "Task", %s, "End": true, "Catch": [{"ErrorEquals": ["States.TaskFailed"], "Next": "C"}]},
		"C": {"Type": "Pass", "Result": "caught", "End": true}}}`, fields)
}

func TestSFN_ServiceTasks(t *testing.T) {
	client := newSFNClient(t)
	function := sfnEchoFunction(t, client)
	functionArn := "arn:aws:lambda:us-east-1:000000000000:function:" + function
	queue := createSNSTestQueue(t, uniqueName("sfn-task"), nil)
	queueURL, _ := json.Marshal(queue)
	input := fmt.Sprintf(`{"queue": %s, "v": 1, "in": {"w": 2}}`, queueURL)
	// An error of the call itself is named after the Lambda exception.
	notFound := func(fields string) string {
		return strings.Replace(sfnCaughtTask(fields), "States.TaskFailed", "Lambda.ResourceNotFoundException", 1)
	}

	cases := map[string]string{
		"sqs:sendMessage sends the MessageBody object": sfnCaughtTask(`"Resource": "arn:aws:states:::sqs:sendMessage",
			"Parameters": {"QueueUrl.$": "$.queue", "MessageBody": {"order.$": "$.v"}},
			"ResultSelector": {"md5.$": "$.MD5OfMessageBody"}`),
		"sqs:sendMessage to a missing queue": sfnCaughtTask(`"Resource": "arn:aws:states:::sqs:sendMessage",
			"Parameters": {"QueueUrl": "http://localhost:4566/000000000000/sfn-missing", "MessageBody": "m"}`),
		"a callback message that cannot be sent": sfnCaughtTask(
			`"Resource": "arn:aws:states:::sqs:sendMessage.waitForTaskToken", "TimeoutSeconds": 8,
			"Parameters": {"QueueUrl": "http://localhost:4566/000000000000/sfn-missing",
				"MessageBody": {"token.$": "$$.Task.Token"}}`),
		"lambda:invoke wraps the Payload": sfnCaughtTask(fmt.Sprintf(`"Resource": "arn:aws:states:::lambda:invoke",
			"Parameters": {"FunctionName": %q, "Payload": {"v.$": "$.v"}},
			"ResultSelector": {"status.$": "$.StatusCode", "payload.$": "$.Payload"}`, function)),
		"lambda:invoke of a missing version": sfnCaughtTask(fmt.Sprintf(`"Resource": "arn:aws:states:::lambda:invoke",
			"Parameters": {"FunctionName": %q, "Qualifier": "7", "Payload": {}}`, function)),
		"lambda:invoke of a missing function": notFound(`"Resource": "arn:aws:states:::lambda:invoke",
			"Parameters": {"FunctionName": "sfn-missing", "Payload": {}}`),
		"lambda:invoke waits for the task token": sfnCaughtTask(fmt.Sprintf(
			`"Resource": "arn:aws:states:::lambda:invoke.waitForTaskToken", "TimeoutSeconds": 8,
			"Parameters": {"FunctionName": %q, "Payload": {"token.$": "$$.Task.Token"}}`, function)),
		"a function ARN gets the Parameters": sfnCaughtTask(fmt.Sprintf(
			`"Resource": %q, "Parameters": {"only.$": "$.v"}`, functionArn)),
		"a function ARN gets the InputPath":     sfnCaughtTask(fmt.Sprintf(`"Resource": %q, "InputPath": "$.in"`, functionArn)),
		"a function ARN with a missing version": notFound(fmt.Sprintf(`"Resource": %q`, functionArn+":7")),
		"a function that throws while the task waits for its token": fmt.Sprintf(`{"StartAt": "T", "States": {"T": {
			"Type": "Task", "Resource": "arn:aws:states:::lambda:invoke.waitForTaskToken", "TimeoutSeconds": 8,
			"End": true, "Parameters": {"FunctionName": %q, "Payload": {"unused.$": "$$.Task.Token",
				"Throw": {"errorType": "Order.Rejected"}}}}}}`, function),
		"lambda:invoke of a function that throws": fmt.Sprintf(`{"StartAt": "T", "States": {"T": {"Type": "Task",
			"Resource": "arn:aws:states:::lambda:invoke", "End": true, "Parameters": {"FunctionName": %q,
				"Payload": {"Throw": {"errorType": "Order.Rejected", "errorMessage": "no stock"}}}}}}`, function),
		"a function ARN of a function that throws without an errorType": fmt.Sprintf(`{"StartAt": "T", "States": {
			"T": {"Type": "Task", "Resource": %q, "End": true,
				"Parameters": {"Throw": {"errorMessage": "no stock"}}}}}`, functionArn),
	}

	results := make(map[string]sfnResult, len(cases))
	for name, definition := range cases {
		results[name] = runSFN(t, client, definition, input)
	}

	golden.New(t).Assert(t.Name(), results)
}

// sfnWorker polls an activity and reports what Step Functions answers.
type sfnWorker struct {
	t        *testing.T
	client   *sfn.Client
	activity string
}

// poll returns the token and input of the next task.
func (w sfnWorker) poll() (token, input string) {
	w.t.Helper()

	ctx, cancel := context.WithTimeout(w.t.Context(), 10*time.Second)
	defer cancel()

	out, err := w.client.GetActivityTask(ctx, &sfn.GetActivityTaskInput{ActivityArn: aws.String(w.activity)})
	if err != nil || aws.ToString(out.TaskToken) == "" {
		w.t.Fatalf("GetActivityTask: %v, want a task", err)
	}

	return aws.ToString(out.TaskToken), aws.ToString(out.Input)
}

func (w sfnWorker) succeed(token, output string) error {
	_, err := w.client.SendTaskSuccess(w.t.Context(), &sfn.SendTaskSuccessInput{
		TaskToken: aws.String(token), Output: aws.String(output),
	})

	return err
}

func (w sfnWorker) fail(token, name, cause string) {
	w.t.Helper()

	_, err := w.client.SendTaskFailure(w.t.Context(), &sfn.SendTaskFailureInput{
		TaskToken: aws.String(token), Error: aws.String(name), Cause: aws.String(cause),
	})
	if err != nil {
		w.t.Fatal(err)
	}
}

func (w sfnWorker) heartbeat(token string) error {
	_, err := w.client.SendTaskHeartbeat(w.t.Context(), &sfn.SendTaskHeartbeatInput{TaskToken: aws.String(token)})

	return err
}

func TestSFN_ActivityTasks(t *testing.T) {
	client := newSFNClient(t)

	activity, err := client.CreateActivity(t.Context(), &sfn.CreateActivityInput{Name: aws.String(uniqueName("sfn-work"))})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteActivity(context.Background(), &sfn.DeleteActivityInput{ActivityArn: activity.ActivityArn})
	})

	worker := sfnWorker{t: t, client: client, activity: aws.ToString(activity.ActivityArn)}
	retried := createSFNStateMachine(t, client, fmt.Sprintf(`{"StartAt": "W", "States": {"W": {"Type": "Task",
		"Resource": %q, "Parameters": {"job.$": "$.n"}, "End": true,
		"Retry": [{"ErrorEquals": ["Flaky"], "IntervalSeconds": 1, "MaxAttempts": 1}]}}}`, worker.activity))
	caught := createSFNStateMachine(t, client, fmt.Sprintf(`{"StartAt": "W", "States": {
		"W": {"Type": "Task", "Resource": %q, "End": true,
			"Catch": [{"ErrorEquals": ["Rejected"], "ResultPath": "$.error", "Next": "H"}]},
		"H": {"Type": "Pass", "End": true}}}`, worker.activity))

	got := map[string]any{}

	arn := startSFNExecution(t, client, retried, `{"n": 1}`)
	token, input := worker.poll()
	got["task input"] = input

	if err := worker.heartbeat(token); err != nil {
		t.Errorf("SendTaskHeartbeat: %v", err)
	}

	worker.fail(token, "Flaky", "once")
	token, _ = worker.poll()

	// The task stays open after an output that is refused.
	got["success with an output that is not JSON"] = apiErrorOf(t, worker.succeed(token, `{nope`))["Code"]

	if err := worker.succeed(token, `{"done":true}`); err != nil {
		t.Fatal(err)
	}

	got["succeeds on the retry"] = awaitSFNResult(t, client, arn)
	got["success for a completed task"] = apiErrorOf(t, worker.succeed(token, `{}`))["Code"]
	got["heartbeat for a completed task"] = apiErrorOf(t, worker.heartbeat(token))["Code"]
	got["success for an unknown token"] = apiErrorOf(t, worker.succeed("unknown", `{}`))["Code"]
	got["heartbeat for an unknown token"] = apiErrorOf(t, worker.heartbeat("unknown"))["Code"]

	arn = startSFNExecution(t, client, retried, `{"n": 2}`)

	for range 2 {
		token, _ = worker.poll()
		worker.fail(token, "Flaky", "again")
	}

	got["gives up after MaxAttempts"] = awaitSFNResult(t, client, arn)

	arn = startSFNExecution(t, client, caught, `{"n": 3}`)
	token, _ = worker.poll()
	worker.fail(token, "Rejected", "not today")
	got["Catch adds Error and Cause at ResultPath"] = awaitSFNResult(t, client, arn)

	golden.New(t).Assert(t.Name(), got)
}

// sfnEvents returns an execution's history without the timestamps, the unset
// fields and the given names.
func sfnEvents(t *testing.T, client *sfn.Client, executionArn string, includeData *bool, names *strings.Replacer) []map[string]any {
	t.Helper()

	out, err := client.GetExecutionHistory(t.Context(), &sfn.GetExecutionHistoryInput{
		ExecutionArn: aws.String(executionArn), IncludeExecutionData: includeData,
	})
	if err != nil {
		t.Fatal(err)
	}

	encoded, err := json.Marshal(out.Events)
	if err != nil {
		t.Fatal(err)
	}

	var events []map[string]any
	if err := json.Unmarshal([]byte(names.Replace(string(encoded))), &events); err != nil {
		t.Fatal(err)
	}

	for _, event := range events {
		delete(event, "Timestamp")

		for field, value := range event {
			if value == nil {
				delete(event, field)
			}
		}
	}

	return events
}

func TestSFN_ExecutionHistory(t *testing.T) {
	client := newSFNClient(t)
	function := sfnEchoFunction(t, client)
	functionArn := "arn:aws:lambda:us-east-1:000000000000:function:" + function

	activity := func(name string) string {
		out, err := client.CreateActivity(t.Context(), &sfn.CreateActivityInput{Name: aws.String(uniqueName(name))})
		if err != nil {
			t.Fatal(err)
		}

		t.Cleanup(func() {
			_, _ = client.DeleteActivity(context.Background(), &sfn.DeleteActivityInput{ActivityArn: out.ActivityArn})
		})

		return aws.ToString(out.ActivityArn)
	}
	worked, ignored := activity("sfn-worked"), activity("sfn-ignored")

	// One branch and one item, so that the events have one order.
	machine := createSFNStateMachine(t, client, fmt.Sprintf(`{"StartAt": "P", "States": {
		"P": {"Type": "Pass", "Next": "M"},
		"M": {"Type": "Map", "ItemsPath": "$.items", "ResultPath": "$.mapped", "Next": "R",
			"ItemProcessor": {"StartAt": "I", "States": {"I": {"Type": "Succeed"}}}},
		"R": {"Type": "Parallel", "ResultPath": "$.both", "Next": "C",
			"Branches": [{"StartAt": "B", "States": {"B": {"Type": "Wait", "Seconds": 1, "End": true}}}]},
		"C": {"Type": "Choice", "Choices": [{"Variable": "$.items", "IsPresent": true, "Next": "T"}]},
		"T": {"Type": "Task", "Resource": "arn:aws:states:::lambda:invoke", "ResultPath": "$.invoked",
			"Parameters": {"FunctionName": %q, "Payload": {"v": 1}}, "Next": "F"},
		"F": {"Type": "Task", "Resource": %q, "Parameters": {"Throw": {"errorType": "Order.Rejected"}},
			"Catch": [{"ErrorEquals": ["States.ALL"], "ResultPath": "$.thrown", "Next": "A"}], "Next": "A"},
		"A": {"Type": "Task", "Resource": %q, "Parameters": {"job": 1}, "ResultPath": "$.worked",
			"TimeoutSeconds": 60, "HeartbeatSeconds": 30, "Next": "G"},
		"G": {"Type": "Task", "Resource": %q, "TimeoutSeconds": 1, "End": true,
			"Catch": [{"ErrorEquals": ["States.Timeout"], "Next": "E"}]},
		"E": {"Type": "Fail", "Error": "Gave.Up"}}}`, function, functionArn, worked, ignored))

	arn := startSFNExecution(t, client, machine, `{"items": [1]}`)

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()

	task, err := client.GetActivityTask(ctx, &sfn.GetActivityTaskInput{ActivityArn: &worked, WorkerName: aws.String("w1")})
	if err != nil || aws.ToString(task.TaskToken) == "" {
		t.Fatalf("GetActivityTask: %v, want a task", err)
	}

	if _, err := client.SendTaskSuccess(t.Context(), &sfn.SendTaskSuccessInput{
		TaskToken: task.TaskToken, Output: aws.String(`{"ok":true}`),
	}); err != nil {
		t.Fatal(err)
	}

	awaitSFNResult(t, client, arn)

	names := strings.NewReplacer(function, "<function>", worked, "<worked>", ignored, "<ignored>")
	without := sfnEvents(t, client, arn, aws.Bool(false), names)

	golden.New(t, golden.WithIgnoreOrder(false)).Assert(t.Name(), map[string]any{
		"events": sfnEvents(t, client, arn, nil, names),
		// ExecutionStarted, PassStateEntered and PassStateExited.
		"without execution data": without[:3],
	})
}

func TestSFN_ChildExecutions(t *testing.T) {
	client := newSFNClient(t)
	echo := createSFNStateMachine(t, client, `{"StartAt": "P", "States": {"P": {"Type": "Pass", "End": true}}}`)
	broken := createSFNStateMachine(t, client, `{"StartAt": "F", "States": {"F": {"Type": "Fail", "Error": "Boom"}}}`)
	name := uniqueName("child")

	call := func(resource, child, extra string) string {
		return sfnCaughtTask(fmt.Sprintf(`"Resource": "arn:aws:states:::states:%s",
			"Parameters": {"StateMachineArn": %q, "Input": {"a.$": "$.a"}%s}`, resource, child, extra))
	}

	got := map[string]any{
		"a failed child fails the task": runSFN(t, client, call("startExecution.sync", broken, ""), `{"a": 1}`),
	}

	for _, sync := range []string{"startExecution.sync", "startExecution.sync:2"} {
		result := runSFN(t, client, call(sync, echo, ""), `{"a": 1}`)

		// A map keeps the case of the names, which a path has to match.
		var child map[string]json.RawMessage
		if err := json.Unmarshal([]byte(result.Output), &child); err != nil {
			t.Fatalf("output of %s: %+v", sync, result)
		}

		got[sync] = []string{string(child["Status"]), string(child["Output"])}
	}

	// kumo bounds how deep executions nest, so that a machine that starts
	// itself ends.
	self := uniqueName("sfn-self")
	recursive := createPagingStateMachine(t, client, self, sfnCaughtTask(fmt.Sprintf(
		`"Resource": "arn:aws:states:::states:startExecution.sync",
		"Parameters": {"StateMachineArn": "arn:aws:states:us-east-1:000000000000:stateMachine:%s"}`, self)))
	awaitSFNResult(t, client, startSFNExecution(t, client, recursive, `{}`))

	nested, err := client.ListExecutions(t.Context(), &sfn.ListExecutionsInput{
		StateMachineArn: aws.String(recursive),
	})
	if err != nil {
		t.Fatal(err)
	}

	got["executions of a machine that starts itself"] = len(nested.Executions)

	started := runSFN(t, client, call("startExecution", echo, fmt.Sprintf(`, "Name": %q`, name)), `{"a": 2}`)
	childArn := strings.Replace(echo, ":stateMachine:", ":execution:", 1) + ":" + name

	var startedChild map[string]any
	if err := json.Unmarshal([]byte(started.Output), &startedChild); err != nil {
		t.Fatalf("output without .sync: %+v", started)
	}

	got["without .sync the output names the child"] = []any{
		started.Status, startedChild["ExecutionArn"] == childArn, startedChild["StartDate"] != nil,
	}
	got["the child has the Name and Input"] = awaitSFNResult(t, client, childArn)
	got["a stopped parent stops its child"], got["a timed out parent stops its child"] = sfnAbandonedChildren(t, client)

	golden.New(t).Assert(t.Name(), got)
}

// sfnAbandonedChildren runs two parents that end while their .sync child runs,
// and returns how the children ended.
func sfnAbandonedChildren(t *testing.T, client *sfn.Client) (stopped, timedOut sfnResult) {
	t.Helper()

	activity, err := client.CreateActivity(t.Context(), &sfn.CreateActivityInput{Name: aws.String(uniqueName("sfn-child"))})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteActivity(context.Background(), &sfn.DeleteActivityInput{ActivityArn: activity.ActivityArn})
	})

	child := createSFNStateMachine(t, client, fmt.Sprintf(
		`{"StartAt": "W", "States": {"W": {"Type": "Task", "Resource": %q, "End": true}}}`,
		aws.ToString(activity.ActivityArn)))

	start := func(name, limit string) (parent, childArn string) {
		machine := createSFNStateMachine(t, client, fmt.Sprintf(`{%s "StartAt": "T", "States": {"T": {
			"Type": "Task", "Resource": "arn:aws:states:::states:startExecution.sync", "End": true,
			"Parameters": {"StateMachineArn": %q, "Name": %q}}}}`, limit, child, name))

		return startSFNExecution(t, client, machine, `{}`),
			strings.Replace(child, ":stateMachine:", ":execution:", 1) + ":" + name
	}

	worker := sfnWorker{t: t, client: client, activity: aws.ToString(activity.ActivityArn)}

	parent, childArn := start(uniqueName("stopped"), "")
	worker.poll()

	if _, err := client.StopExecution(t.Context(), &sfn.StopExecutionInput{ExecutionArn: &parent}); err != nil {
		t.Fatal(err)
	}

	stopped = awaitSFNResult(t, client, childArn)

	parent, childArn = start(uniqueName("timed-out"), `"TimeoutSeconds": 1,`)
	awaitSFNResult(t, client, parent)

	return stopped, awaitSFNResult(t, client, childArn)
}

// describeSFNMapRun returns what the execution's only Map Run tells.
func describeSFNMapRun(t *testing.T, client *sfn.Client, executionArn string) map[string]any {
	t.Helper()

	runs, err := client.ListMapRuns(t.Context(), &sfn.ListMapRunsInput{ExecutionArn: aws.String(executionArn)})
	if err != nil || len(runs.MapRuns) != 1 {
		t.Fatalf("ListMapRuns: %v, want one Map Run", err)
	}

	run, err := client.DescribeMapRun(t.Context(), &sfn.DescribeMapRunInput{MapRunArn: runs.MapRuns[0].MapRunArn})
	if err != nil {
		t.Fatal(err)
	}

	if run.StartDate == nil || run.StopDate == nil || aws.ToString(run.ExecutionArn) != executionArn {
		t.Errorf("Map Run of %s: start %v, stop %v", aws.ToString(run.ExecutionArn), run.StartDate, run.StopDate)
	}

	return map[string]any{
		"status": string(run.Status), "items": run.ItemCounts, "maxConcurrency": run.MaxConcurrency,
		"toleratedCount": run.ToleratedFailureCount, "toleratedPercentage": run.ToleratedFailurePercentage,
	}
}

// sfnDistributedMap is a machine of one distributed Map whose items pass
// through the states of processor.
func sfnDistributedMap(fields, processor string) string {
	return fmt.Sprintf(`{"StartAt": "M", "States": {"M": {"Type": "Map", %s, "End": true,
		"ItemProcessor": {"ProcessorConfig": {"Mode": "DISTRIBUTED", "ExecutionType": "STANDARD"}, %s}}}}`,
		fields, processor)
}

const sfnPassProcessor = `"StartAt": "P", "States": {"P": {"Type": "Pass", "End": true}}`

func TestSFN_DistributedMapFailures(t *testing.T) {
	client := newSFNClient(t)

	processor := `"StartAt": "C", "States": {
		"C": {"Type": "Choice", "Choices": [{"Variable": "$.n", "NumericEquals": 3, "Next": "F"}], "Default": "S"},
		"F": {"Type": "Fail", "Error": "Odd.Item"}, "S": {"Type": "Succeed"}}`
	input := `{"items": [{"n": 1}, {"n": 2}, {"n": 3}, {"n": 4}], "none": 0, "one": 1, "quarter": 25, "tenth": 10}`

	got := map[string]any{}

	for name, tolerance := range map[string]string{
		"no tolerance":        `"MaxConcurrencyPath": "$.one"`,
		"count reached":       `"ToleratedFailureCountPath": "$.one"`,
		"count exceeded":      `"ToleratedFailureCountPath": "$.none"`,
		"percentage reached":  `"ToleratedFailurePercentagePath": "$.quarter"`,
		"percentage exceeded": `"ToleratedFailurePercentagePath": "$.tenth"`,
	} {
		machine := createSFNStateMachine(t, client,
			sfnDistributedMap(`"ItemsPath": "$.items", `+tolerance, processor))
		arn := startSFNExecution(t, client, machine, input)
		result := awaitSFNResult(t, client, arn)

		// Without a tolerance the items still running are canceled, so the
		// counts depend on the order they ran in.
		if name == "no tolerance" {
			got[name] = result.Status

			continue
		}

		got[name] = []any{result, describeSFNMapRun(t, client, arn)}
	}

	// A batch that fails counts as many times as it has items.
	batched := createSFNStateMachine(t, client, sfnDistributedMap(
		`"ItemsPath": "$.items", "ItemBatcher": {"MaxItemsPerBatch": 2}, "ToleratedFailureCount": 3`,
		`"StartAt": "F", "States": {"F": {"Type": "Fail", "Error": "Bad.Batch"}}`))
	arn := startSFNExecution(t, client, batched, input)
	got["more items failed than batches"] = awaitSFNResult(t, client, arn).Error

	inline := startSFNExecution(t, client, createSFNStateMachine(t, client, `{"StartAt": "M", "States": {"M": {
		"Type": "Map", "End": true, "ItemProcessor": {`+sfnPassProcessor+`}}}}`), `[1]`)
	awaitSFNResult(t, client, inline)

	runs, err := client.ListMapRuns(t.Context(), &sfn.ListMapRunsInput{ExecutionArn: aws.String(inline)})
	if err != nil {
		t.Fatal(err)
	}

	got["Map Runs of an inline Map"] = len(runs.MapRuns)

	golden.New(t).Assert(t.Name(), got)
}

func TestSFN_DistributedMapOverS3(t *testing.T) {
	client := newSFNClient(t)
	objects := newS3Client(t)
	bucket := uniqueName("sfn-map")

	if _, err := objects.CreateBucket(t.Context(), &s3.CreateBucketInput{Bucket: aws.String(bucket)}); err != nil {
		t.Fatal(err)
	}

	for key, body := range map[string]string{
		"items.csv": "id,name\n1,a\n2,b\n3,c\n4,d\n", "items.jsonl": "{\"n\":1}\n{\"n\":2}\n",
		"in/a.json": "a", "in/bb.json": "bb", "other.json": "o",
	} {
		_, err := objects.PutObject(t.Context(), &s3.PutObjectInput{
			Bucket: aws.String(bucket), Key: aws.String(key), Body: strings.NewReader(body),
		})
		if err != nil {
			t.Fatal(err)
		}
	}

	read := func(config, key string) string {
		return fmt.Sprintf(`"ItemReader": {"Resource": "arn:aws:states:::s3:getObject", "ReaderConfig": %s,
			"Parameters": {"Bucket": %q, "Key": %q}}`, config, bucket, key)
	}
	write := func(config, to string) string {
		return fmt.Sprintf(`"ResultWriter": {"Resource": "arn:aws:states:::s3:putObject", "WriterConfig": %s,
			"Parameters": {"Bucket": %q, "Prefix": "out"}}`, config, to)
	}

	got := map[string]any{}

	for name, definition := range map[string]string{
		"JSON lines": sfnDistributedMap(read(`{"InputType": "JSONL"}`, "items.jsonl"), sfnPassProcessor),
		"CSV with given headers, up to MaxItemsPath": sfnDistributedMap(read(
			`{"InputType": "CSV", "CSVHeaderLocation": "GIVEN", "CSVHeaders": ["x", "y"], "MaxItemsPath": "$.max"}`,
			"items.csv"), sfnPassProcessor),
		"objects under a Prefix": sfnDistributedMap(fmt.Sprintf(`"ItemReader": {
			"Resource": "arn:aws:states:::s3:listObjectsV2", "Parameters": {"Bucket": %q, "Prefix.$": "$.prefix"}},
			"ItemSelector": {"key.$": "$$.Map.Item.Value.Key", "size.$": "$$.Map.Item.Value.Size"}`, bucket),
			sfnPassProcessor),
		"batches limited by bytes": sfnDistributedMap(
			`"ItemsPath": "$.words", "ItemBatcher": {"MaxInputBytesPerBatch": 12}`, sfnPassProcessor),
		"a missing object": sfnDistributedMap(read(`{"InputType": "JSON"}`, "missing.json"), sfnPassProcessor),
		"results in a missing bucket": sfnDistributedMap(
			`"ItemsPath": "$.words", `+write(`{}`, "sfn-missing-bucket"), sfnPassProcessor),
		"LOAD_AND_FLATTEN is not implemented": sfnDistributedMap(fmt.Sprintf(`"ItemReader": {
			"Resource": "arn:aws:states:::s3:listObjectsV2", "ReaderConfig": {"Transformation": "LOAD_AND_FLATTEN"},
			"Parameters": {"Bucket": %q}}`, bucket), sfnPassProcessor),
		"an ItemBatcher without a limit": sfnDistributedMap(`"ItemsPath": "$.words", "ItemBatcher": {}`, sfnPassProcessor),
		"an ItemReader on an inline Map": fmt.Sprintf(`{"StartAt": "M", "States": {"M": {"Type": "Map", %s,
			"ItemProcessor": {%s}, "End": true}}}`, read(`{"InputType": "JSONL"}`, "items.jsonl"), sfnPassProcessor),
	} {
		result := runSFN(t, client, definition, `{"max": 2, "prefix": "in/", "words": ["aaa", "bbb", "ccc"]}`)
		got[name] = []string{result.Status, result.Output}
	}

	// state holds further fields of the Map state.
	for name, writer := range map[string]struct{ batch, config, processor, state string }{
		"batched CSV written as JSON": {`"MaxItemsPerBatch": 2`, `{"Transformation": "COMPACT"}`, sfnPassProcessor, ""},
		"flattened JSON lines": {
			`"MaxItemsPerBatchPath": "$.two"`, `{"OutputType": "JSONL", "Transformation": "FLATTEN"}`,
			`"StartAt": "P", "States": {"P": {"Type": "Pass", "Result": [1, 2], "End": true}}`, "",
		},
		"child executions, the default": {`"MaxItemsPerBatch": 2`, `{}`, sfnPassProcessor, ""},
		"a failed child has its own file": {
			`"MaxItemsPerBatch": 2`, `{}`,
			`"StartAt": "F", "States": {"F": {"Type": "Fail", "Error": "Item.Bad", "Cause": "no"}}`,
			`"ToleratedFailurePercentage": 100, `,
		},
	} {
		machine := createSFNStateMachine(t, client, sfnDistributedMap(
			read(`{"InputType": "CSV", "CSVHeaderLocation": "FIRST_ROW", "MaxItems": 3}`, "items.csv")+
				fmt.Sprintf(`, "ItemBatcher": {%s, "BatchInput": {"tag.$": "$.tag"}}, `, writer.batch)+
				writer.state+write(writer.config, bucket), writer.processor))
		arn := startSFNExecution(t, client, machine, `{"tag": "t", "two": 2}`)

		var output struct {
			MapRunArn           string
			ResultWriterDetails struct{ Bucket, Key string }
		}

		result := awaitSFNResult(t, client, arn)
		if err := json.Unmarshal([]byte(result.Output), &output); err != nil || output.MapRunArn == "" {
			t.Fatalf("output of %s: %+v", name, result)
		}

		export := readSFNExport(t, objects, output.ResultWriterDetails.Bucket, output.ResultWriterDetails.Key,
			machine[strings.LastIndex(machine, ":")+1:])
		got[name] = []any{export, describeSFNMapRun(t, client, arn)}
	}

	golden.New(t).Assert(t.Name(), got)
}

// sfnExportVaries matches what differs between two exports of the same items.
var sfnExportVaries = []struct {
	pattern *regexp.Regexp
	with    string
}{
	{regexp.MustCompile(`[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}`), "ID"},
	{regexp.MustCompile(`\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d\.\d{3}Z`), "TIME"},
	{regexp.MustCompile(`"Size":\d+`), `"Size":0`},
}

// readSFNExport reads the manifest of a Map Run and the result files it names,
// keyed by object key.
func readSFNExport(t *testing.T, objects *s3.Client, bucket, manifestKey, machineName string) map[string]string {
	t.Helper()

	export := map[string]string{}
	read := func(key string) []byte {
		t.Helper()

		object, err := objects.GetObject(t.Context(), &s3.GetObjectInput{Bucket: aws.String(bucket), Key: aws.String(key)})
		if err != nil {
			t.Fatalf("result object %q: %v", key, err)
		}

		body, err := io.ReadAll(object.Body)
		if err != nil {
			t.Fatal(err)
		}

		content, name := strings.NewReplacer(machineName, "NAME", bucket, "BUCKET").Replace(string(body)), key
		for _, varies := range sfnExportVaries {
			content = varies.pattern.ReplaceAllString(content, varies.with)
			name = varies.pattern.ReplaceAllString(name, varies.with)
		}

		export[name] = content

		return body
	}

	var manifest struct {
		ResultFiles map[string][]struct{ Key string }
	}

	if err := json.Unmarshal(read(manifestKey), &manifest); err != nil {
		t.Fatalf("manifest %q: %v", manifestKey, err)
	}

	for _, files := range manifest.ResultFiles {
		for _, file := range files {
			read(file.Key)
		}
	}

	return export
}
