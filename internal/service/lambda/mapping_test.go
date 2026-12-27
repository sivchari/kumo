package lambda

import (
	"errors"
	"testing"
)

const testSourceARN = "arn:aws:sqs:ap-northeast-1:000000000000:q"

// errorType returns the Lambda error type of err, "" for none.
func errorType(err error) string {
	var lambdaErr *FunctionError
	if errors.As(err, &lambdaErr) {
		return lambdaErr.Type
	}

	return ""
}

func TestCreateEventSourceMapping_Conflict(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		source string
		second string
		want   string
	}{
		{name: "same queue", source: testSourceARN, second: testSourceARN, want: ErrResourceConflict},
		{
			name:   "same stream",
			source: "arn:aws:kinesis:ap-northeast-1:000000000000:stream/s",
			second: "arn:aws:kinesis:ap-northeast-1:000000000000:stream/s",
			want:   ErrResourceConflict,
		},
		{name: "another queue", source: testSourceARN, second: testSourceARN + "2"},
		// A cluster is read per topic, which kumo does not model.
		{
			name:   "same Kafka cluster",
			source: "arn:aws:kafka:ap-northeast-1:000000000000:cluster/c/1",
			second: "arn:aws:kafka:ap-northeast-1:000000000000:cluster/c/1",
		},
		{name: "no source"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			s := newTestStorageWithFunctions(t, testFunctionName, "other")
			create := func(function, source string) error {
				_, err := s.CreateEventSourceMapping(t.Context(), &CreateEventSourceMappingRequest{
					FunctionName: function, EventSourceArn: source,
				})

				return err
			}

			if err := create(testFunctionName, tt.source); err != nil {
				t.Fatalf("first create: %v", err)
			}

			if err := create("other", tt.source); err != nil {
				t.Errorf("another function on the same source: %v", err)
			}

			if err := create(testFunctionName, tt.second); errorType(err) != tt.want {
				t.Errorf("second create = %v, want error type %q", err, tt.want)
			}
		})
	}
}

func TestUpdateEventSourceMapping_Conflict(t *testing.T) {
	t.Parallel()

	s := newTestStorageWithFunctions(t, testFunctionName, "other")

	functions := []string{testFunctionName, "other"}
	mappings := make([]*EventSourceMapping, 0, len(functions))

	for _, function := range functions {
		m, err := s.CreateEventSourceMapping(t.Context(), &CreateEventSourceMappingRequest{
			FunctionName: function, EventSourceArn: testSourceARN,
		})
		if err != nil {
			t.Fatalf("create for %s: %v", function, err)
		}

		mappings = append(mappings, m)
	}

	_, err := s.UpdateEventSourceMapping(t.Context(), mappings[1].UUID,
		&UpdateEventSourceMappingRequest{FunctionName: testFunctionName})
	if errorType(err) != ErrResourceConflict {
		t.Errorf("moving a mapping onto another = %v, want a conflict", err)
	}

	// Naming the function a mapping already has is no conflict with itself.
	if _, err := s.UpdateEventSourceMapping(t.Context(), mappings[0].UUID,
		&UpdateEventSourceMappingRequest{FunctionName: testFunctionName, BatchSize: 5}); err != nil {
		t.Errorf("update in place: %v", err)
	}
}

func TestListEventSourceMappings_FunctionNameFormats(t *testing.T) {
	t.Parallel()

	s := newTestStorageWithFunctions(t, testFunctionName, "deleted")

	for _, function := range []string{testFunctionName, "deleted"} {
		if _, err := s.CreateEventSourceMapping(t.Context(), &CreateEventSourceMappingRequest{
			FunctionName: function, EventSourceArn: testSourceARN,
		}); err != nil {
			t.Fatalf("create for %s: %v", function, err)
		}
	}

	// Mappings outlive their function.
	if err := s.DeleteFunction(t.Context(), "deleted"); err != nil {
		t.Fatalf("DeleteFunction: %v", err)
	}

	const arn = "arn:aws:lambda:ap-northeast-1:000000000000:function:"

	tests := []struct {
		name         string
		functionName string
		want         int
	}{
		{name: "name", functionName: testFunctionName, want: 1},
		{name: "full ARN", functionName: arn + testFunctionName, want: 1},
		{name: "partial ARN", functionName: "000000000000:function:my-fn", want: 1},
		{name: "partial ARN of a deleted function", functionName: "000000000000:function:deleted", want: 1},
		{name: "another account", functionName: "111111111111:function:my-fn"},
		{name: "missing function", functionName: "missing"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			mappings, _, err := s.ListEventSourceMappings(t.Context(), tt.functionName, "", "", 0)
			if err != nil {
				t.Fatalf("ListEventSourceMappings: %v", err)
			}

			// An empty result is an empty list, not null.
			if len(mappings) != tt.want || mappings == nil {
				t.Errorf("mappings = %#v, want %d", mappings, tt.want)
			}
		})
	}
}
