package sfn

import (
	"fmt"
	"slices"
	"testing"
)

// validEveryState has every state type, reached through Next, Default,
// Choices and Catch, a callback task with a nested token and an activity.
const validEveryState = `{"StartAt": "C", "States": {
	"C": {"Type": "Choice", "Default": "W", "Choices": [{"Variable": "$.m", "IsPresent": true, "Next": "P"}]},
	"W": {"Type": "Wait", "Seconds": 1, "Next": "P"},
	"P": {"Type": "Parallel", "Next": "M", "Retry": [{"ErrorEquals": ["States.ALL"]}],
		"Catch": [{"ErrorEquals": ["States.ALL"], "Next": "F"}],
		"Branches": [{"StartAt": "A", "States": {"A": {"Type": "Pass", "End": true}}}]},
	"M": {"Type": "Map", "Next": "Q",
		"ItemProcessor": {"StartAt": "I", "States": {"I": {"Type": "Pass", "End": true}}}},
	"Q": {"Type": "Task", "Resource": "arn:aws:states:::sqs:sendMessage.waitForTaskToken", "Next": "Y",
		"Parameters": {"QueueUrl": "q", "MessageBody": {"token.$": "$$.Task.Token"}}},
	"Y": {"Type": "Task", "Resource": "arn:aws:states:us-east-1:000000000000:activity:a", "Next": "S"},
	"S": {"Type": "Succeed"},
	"F": {"Type": "Fail"}}}`

// definitionOf is a machine that starts at "A".
func definitionOf(states string) string {
	return fmt.Sprintf(`{"StartAt": "A", "States": {%s}}`, states)
}

const (
	succeedA       = `"A": {"Type": "Succeed"}`
	distributedMap = `"A": {"Type": "Map", "End": true, "ItemProcessor": {
		"ProcessorConfig": {"Mode": "DISTRIBUTED"%s}, "StartAt": "A", "States": {"A": {"Type": "Succeed"}}}%s}`
	standardExecution = `, "ExecutionType": "STANDARD"`
	schemaErrorAtA    = "ERROR SCHEMA_VALIDATION_FAILED /States/A"
)

// validationCases map a definition to its diagnostics, in order.
var validationCases = map[string]struct {
	definition string
	want       []string
}{
	"every state type": {definition: validEveryState},
	"not JSON":         {"{", []string{"ERROR INVALID_JSON_DESCRIPTION "}},
	"no StartAt or States": {`{}`, []string{
		"ERROR SCHEMA_VALIDATION_FAILED /StartAt", "ERROR SCHEMA_VALIDATION_FAILED /States",
	}},
	"StartAt names no state": {
		`{"StartAt": "B", "States": {` + succeedA + `}}`,
		[]string{"ERROR MISSING_TRANSITION_TARGET /StartAt"},
	},
	"Next names no state": {
		definitionOf(`"A": {"Type": "Pass", "Next": "B"}`),
		[]string{"ERROR MISSING_TRANSITION_TARGET /States/A/Next"},
	},
	"neither Next nor End": {definitionOf(`"A": {"Type": "Pass"}`), []string{"ERROR MISSING_END_STATE /States/A"}},
	"a Type that is no state type": {
		definitionOf(`"A": {"Type": "Pas", "End": true}`),
		[]string{"ERROR SCHEMA_VALIDATION_FAILED /States/A/Type"},
	},
	"Task without Resource": {
		definitionOf(`"A": {"Type": "Task", "End": true}`),
		[]string{"ERROR INVALID_RESOURCE /States/A/Resource"},
	},
	"callback without the token": {
		definitionOf(`"A": {"Type": "Task", "End": true, "Resource": "arn:aws:states:::sqs:sendMessage.waitForTaskToken",
			"Parameters": {"QueueUrl": "q", "MessageBody": "$$.Task.Token"}}`),
		[]string{"ERROR SCHEMA_VALIDATION_FAILED /States/A/Parameters"},
	},
	"callback with the token inside an intrinsic function": {
		definition: definitionOf(`"A": {"Type": "Task", "End": true, "Resource": "arn:aws:states:::sqs:sendMessage.waitForTaskToken",
			"Parameters": {"QueueUrl": "q", "MessageBody.$": "States.Format('token={}', $$.Task.Token)"}}`),
	},
	"intrinsic function that does not exist": {
		definitionOf(`"A": {"Type": "Pass", "End": true, "Parameters": {"a": [{"b.$": "States.Nope($.x)"}]}}`),
		[]string{"ERROR SCHEMA_VALIDATION_FAILED /States/A/Parameters/a[0]/b.$"},
	},
	"Choice without Choices": {
		definitionOf(`"A": {"Type": "Choice"}`),
		[]string{"ERROR SCHEMA_VALIDATION_FAILED /States/A/Choices"},
	},
	"Choice targets": {
		definitionOf(`"A": {"Type": "Choice", "Default": "B", "Choices": [
			{"Variable": "$.v", "IsNull": true}, {"Variable": "$.v", "IsNull": true, "Next": "C"}]}`),
		[]string{
			"ERROR MISSING_TRANSITION_TARGET /States/A/Choices/0/Next",
			"ERROR MISSING_TRANSITION_TARGET /States/A/Choices/1/Next",
			"ERROR MISSING_TRANSITION_TARGET /States/A/Default",
		},
	},
	"Catch targets": {
		definitionOf(`"A": {"Type": "Task", "Resource": "r", "End": true,
			"Catch": [{"ErrorEquals": ["E"]}, {"ErrorEquals": ["E"], "Next": "B"}]}`),
		[]string{
			"ERROR MISSING_TRANSITION_TARGET /States/A/Catch/0/Next",
			"ERROR MISSING_TRANSITION_TARGET /States/A/Catch/1/Next",
		},
	},
	"Parallel without Branches": {
		definitionOf(`"A": {"Type": "Parallel", "End": true}`),
		[]string{"ERROR SCHEMA_VALIDATION_FAILED /States/A/Branches"},
	},
	"error in the second branch": {
		definitionOf(`"A": {"Type": "Parallel", "End": true, "Branches": [
			{"StartAt": "A", "States": {` + succeedA + `}}, {"StartAt": "B", "States": {` + succeedA + `}}]}`),
		[]string{"ERROR MISSING_TRANSITION_TARGET /States/A/Branches/1/StartAt"},
	},
	"Map without a processor": {
		definitionOf(`"A": {"Type": "Map", "End": true}`),
		[]string{schemaErrorAtA},
	},
	"error in ItemProcessor": {
		definitionOf(`"A": {"Type": "Map", "End": true, "ItemProcessor": {"StartAt": "B", "States": {` + succeedA + `}}}`),
		[]string{"ERROR MISSING_TRANSITION_TARGET /States/A/ItemProcessor/StartAt"},
	},
	"error in Iterator": {
		definitionOf(`"A": {"Type": "Map", "End": true, "Iterator": {"StartAt": "B", "States": {` + succeedA + `}}}`),
		[]string{"ERROR MISSING_TRANSITION_TARGET /States/A/Iterator/StartAt"},
	},
	"fields the state type does not have": {
		definitionOf(`"A": {"Type": "Pass", "Next": "F", "ResultSelector": {},
				"Retry": [{"ErrorEquals": ["E"]}], "Catch": [{"ErrorEquals": ["E"], "Next": "F"}]},
			"F": {"Type": "Fail", "InputPath": "$", "OutputPath": "$", "ResultPath": "$", "Parameters": {}}`),
		[]string{
			"ERROR SCHEMA_VALIDATION_FAILED /States/A/ResultSelector",
			"ERROR SCHEMA_VALIDATION_FAILED /States/A/Retry",
			"ERROR SCHEMA_VALIDATION_FAILED /States/A/Catch",
			"ERROR SCHEMA_VALIDATION_FAILED /States/F/InputPath",
			"ERROR SCHEMA_VALIDATION_FAILED /States/F/OutputPath",
			"ERROR SCHEMA_VALIDATION_FAILED /States/F/ResultPath",
			"ERROR SCHEMA_VALIDATION_FAILED /States/F/Parameters",
		},
	},
	"Wait with no duration": {
		definitionOf(`"A": {"Type": "Wait", "End": true}`),
		[]string{schemaErrorAtA},
	},
	"Wait with two durations": {
		definitionOf(`"A": {"Type": "Wait", "End": true, "Seconds": 1, "TimestampPath": "$.t"}`),
		[]string{schemaErrorAtA},
	},
	"distributed Map without ExecutionType": {
		definitionOf(fmt.Sprintf(distributedMap, "", "")),
		[]string{"ERROR SCHEMA_VALIDATION_FAILED /States/A/ItemProcessor/ProcessorConfig/ExecutionType"},
	},
	"distributed fields on an inline Map": {
		definitionOf(`"A": {"Type": "Map", "End": true, "ItemProcessor": {"StartAt": "A", "States": {` + succeedA + `}},
			"ItemReader": {}, "ItemBatcher": {}, "ResultWriter": {},
			"ToleratedFailurePercentage": 1, "ToleratedFailureCount": 1}`),
		[]string{
			"WARNING UNSUPPORTED_RUNTIME_CONSTRUCT /States/A/ItemReader",
			"WARNING UNSUPPORTED_RUNTIME_CONSTRUCT /States/A/ItemBatcher",
			"WARNING UNSUPPORTED_RUNTIME_CONSTRUCT /States/A/ResultWriter",
			"WARNING UNSUPPORTED_RUNTIME_CONSTRUCT /States/A/ToleratedFailurePercentage",
			"WARNING UNSUPPORTED_RUNTIME_CONSTRUCT /States/A/ToleratedFailureCount",
		},
	},
	"constructs kumo does not run": {
		definitionOf(fmt.Sprintf(distributedMap, standardExecution, `,
			"ItemReader": {"Resource": "arn:aws:states:::s3:headObject", "ReaderConfig": {"Transformation": "LOAD_AND_FLATTEN"}},
			"ResultWriter": {"WriterConfig": {"Transformation": "NONE"}}`)),
		[]string{
			"WARNING UNSUPPORTED_RUNTIME_CONSTRUCT /States/A/ItemReader/Resource",
			"WARNING UNSUPPORTED_RUNTIME_CONSTRUCT /States/A/ItemReader/ReaderConfig/Transformation",
			"WARNING UNSUPPORTED_RUNTIME_CONSTRUCT /States/A/ResultWriter/WriterConfig/Transformation",
			"WARNING UNSUPPORTED_RUNTIME_CONSTRUCT /States/A/ResultWriter/WriterConfig",
		},
	},
	"unreachable state": {
		definitionOf(succeedA + `, "B": {"Type": "Succeed"}`),
		[]string{"WARNING UNREACHABLE_STATE /States/B"},
	},
}

func TestValidateStateMachineDefinition(t *testing.T) {
	t.Parallel()

	for name, tt := range validationCases {
		diagnostics := validateStateMachineDefinition(tt.definition)

		got := make([]string, len(diagnostics))
		for i, d := range diagnostics {
			got[i] = d.Severity + " " + d.Code + " " + d.Location
		}

		if !slices.Equal(got, tt.want) {
			t.Errorf("%s:\n got %q\nwant %q", name, got, tt.want)
		}
	}
}
