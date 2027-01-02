package firehose

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

// failingFunction fails its first invocations and returns its records unchanged
// after them.
type failingFunction struct {
	failures, invocations int
}

func (f *failingFunction) InvokeFunction(_ context.Context, _ string, payload []byte) (result []byte, functionError string, err error) {
	f.invocations++
	if f.invocations <= f.failures {
		return []byte(`{"errorMessage":"boom"}`), "Unhandled", nil
	}

	var event transformationEvent
	if err := json.Unmarshal(payload, &event); err != nil {
		return nil, "", fmt.Errorf("event: %w", err)
	}

	response := transformationResponse{}
	for _, record := range event.Records {
		response.Records = append(response.Records,
			transformedRecord{RecordID: record.RecordID, Result: resultOk, Data: "dHJhbnNmb3JtZWQ="})
	}

	result, err = json.Marshal(response)
	if err != nil {
		return nil, "", fmt.Errorf("response: %w", err)
	}

	return result, "", nil
}

// An answer that does not say clearly what became of a record does not deliver
// it.
func TestTransformationAnswers(t *testing.T) {
	t.Parallel()

	ok := transformedRecord{RecordID: "1", Result: resultOk, Data: "bmV3"}

	for _, tt := range []struct {
		name    string
		answers []transformedRecord
		code    string
	}{
		{name: "twice", answers: []transformedRecord{ok, ok}, code: errorLambdaDuplicated},
		{name: "no result", answers: []transformedRecord{{RecordID: "1", Data: "bmV3"}}, code: errorLambdaResponse},
		{name: "not Base64", answers: []transformedRecord{{RecordID: "1", Result: resultOk, Data: "new!"}}, code: errorLambdaData},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			result := processed{}
			result.apply("function", []StoredRecord{{RecordID: "1", Data: []byte("old")}}, tt.answers)

			if len(result.records) != 0 || len(result.failed) != 1 || result.failed[0].code != tt.code {
				t.Errorf("records = %v, failed = %v; want none and one %s", result.records, result.failed, tt.code)
			}
		})
	}
}

// An invocation that fails as a whole is retried as often as the processor
// says, and its records then go to the error output.
func TestDelivery_LambdaRetries(t *testing.T) {
	t.Parallel()

	const lambdaDestination = `,"ProcessingConfiguration":{"Enabled":true,"Processors":[{"Type":"Lambda","Parameters":[` +
		`{"ParameterName":"LambdaArn","ParameterValue":"arn:aws:lambda:us-east-1:000000000000:function:f"}`

	for _, tt := range []struct {
		name        string
		retries     string
		failures    int
		invocations int
		want        []string
	}{
		{name: "succeeds on the last attempt", failures: 3, invocations: 4, want: []string{"transformed"}},
		{
			name: "fails every default attempt", failures: 100, invocations: 4,
			want: []string{`"attemptsMade":4`, `"errorCode":"Lambda.FunctionError"`, `"rawData":"cHV0"`, `"lambdaARN":`},
		},
		{
			name: "configured retries", retries: "1", failures: 100, invocations: 2,
			want: []string{`"attemptsMade":2`},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			synctest.Test(t, func(t *testing.T) {
				function := &failingFunction{failures: tt.failures}
				stored := &buckets{start: time.Now()}
				svc := New(NewMemoryStorage())
				svc.SetTargets(Targets{Objects: stored, Functions: function})
				svc.Start()

				defer func() { _ = svc.Close() }()

				parameters := ""
				if tt.retries != "" {
					parameters = `,{"ParameterName":"NumberOfRetries","ParameterValue":"` + tt.retries + `"}`
				}

				createS3Stream(t, svc, "bucket", atOnce+lambdaDestination+parameters+`]}]}`)
				put(t, svc, "put")
				time.Sleep(time.Minute)
				synctest.Wait()

				objects := stored.objects()
				if function.invocations != tt.invocations || len(objects) != 1 {
					t.Fatalf("invocations = %d, objects = %v; want %d and one", function.invocations, objects, tt.invocations)
				}

				for _, want := range tt.want {
					if !strings.Contains(objects[0].body, want) {
						t.Errorf("object = %s, want %s", objects[0].body, want)
					}
				}
			})
		})
	}
}
