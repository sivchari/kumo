package cligen

import (
	"reflect"
	"strings"

	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	"github.com/aws/aws-sdk-go-v2/service/ecs"
)

// FlagOverride replaces the auto-derived flag kind for a specific Input
// struct field. It is a compiled-in escape hatch: PR1 seeds no entries, this
// only wires up the mechanism so later PRs (e.g. kms Sign/Verify's raw
// message bytes) can hook in without changing discover/flags logic.
type FlagOverride struct {
	Kind FlagKind
	// CustomFunc is the cli package function name to call for a
	// FlagCustomFunc override: func(raw string) (FieldType, error). Empty
	// for every other Kind.
	CustomFunc string
	// Negation names, like a struct field, the second flag of a FlagBool field,
	// which sends false, where the AWS CLI does not call it --no-x, as in
	// "--egress | --ingress".
	Negation string
}

// decodeDynamoDBJSON is the hand-written cli.decodeDynamoDBJSON function
// (cli/support_dynamodb.go) that every dynamodb Input field typed
// map[string]types.AttributeValue below is routed through: AttributeValue is
// a Smithy union (interface) type, so encoding/json cannot unmarshal
// directly into it the way FlagJSONBlob does for plain structs.
const decodeDynamoDBJSON = "decodeDynamoDBJSON"

// serviceKMS is the kumo service name for KMS, referenced from several maps
// below and from sdkbinding.go's service registry.
const serviceKMS = "kms"

// serviceKinesis is the kumo service name for Kinesis, like serviceKMS.
const serviceKinesis = "kinesis"

// fieldExpressionAttributeValues/fieldKey are the DynamoDB Input struct field
// names repeated across fieldOverrides below.
const (
	fieldExpressionAttributeValues = "ExpressionAttributeValues"
	fieldKey                       = "Key"
)

// fieldEgress is required by the network ACL entry operations, and false names
// the ingress rules.
const fieldEgress = "Egress"

// egressFlags are the two flags of fieldEgress.
var egressFlags = FlagOverride{Kind: FlagBool, Negation: "Ingress"}

// fieldEnableExecuteCommand is negated by the AWS CLI's
// --disable-execute-command, not by --no-enable-execute-command.
const fieldEnableExecuteCommand = "EnableExecuteCommand"

// executeCommandFlags are the two flags of fieldEnableExecuteCommand.
var executeCommandFlags = FlagOverride{Kind: FlagBool, Negation: "DisableExecuteCommand"}

// fieldOverrides overrides flag derivation for specific fields, keyed by the
// SDK Input struct's reflect.Type and then by Go field name.
var fieldOverrides = map[reflect.Type]map[string]FlagOverride{
	reflect.TypeOf(ecs.CreateServiceInput{}): {fieldEnableExecuteCommand: executeCommandFlags},
	reflect.TypeOf(ecs.RunTaskInput{}):       {fieldEnableExecuteCommand: executeCommandFlags},
	reflect.TypeOf(ecs.UpdateServiceInput{}): {fieldEnableExecuteCommand: executeCommandFlags},
	reflect.TypeOf(ec2.RunInstancesInput{}): {
		"DisableApiTermination": {Kind: FlagBool, Negation: "EnableApiTermination"},
	},
	reflect.TypeOf(ec2.CreateNetworkAclEntryInput{}): {
		fieldEgress: egressFlags,
	},
	reflect.TypeOf(ec2.ReplaceNetworkAclEntryInput{}): {
		fieldEgress: egressFlags,
	},
	reflect.TypeOf(ec2.DeleteNetworkAclEntryInput{}): {
		fieldEgress: egressFlags,
	},
	reflect.TypeOf(dynamodb.PutItemInput{}): {
		"Item":                         {Kind: FlagCustomFunc, CustomFunc: decodeDynamoDBJSON},
		fieldExpressionAttributeValues: {Kind: FlagCustomFunc, CustomFunc: decodeDynamoDBJSON},
	},
	reflect.TypeOf(dynamodb.GetItemInput{}): {
		fieldKey: {Kind: FlagCustomFunc, CustomFunc: decodeDynamoDBJSON},
	},
	reflect.TypeOf(dynamodb.DeleteItemInput{}): {
		fieldKey:                       {Kind: FlagCustomFunc, CustomFunc: decodeDynamoDBJSON},
		fieldExpressionAttributeValues: {Kind: FlagCustomFunc, CustomFunc: decodeDynamoDBJSON},
	},
	reflect.TypeOf(dynamodb.UpdateItemInput{}): {
		fieldKey:                       {Kind: FlagCustomFunc, CustomFunc: decodeDynamoDBJSON},
		fieldExpressionAttributeValues: {Kind: FlagCustomFunc, CustomFunc: decodeDynamoDBJSON},
	},
	reflect.TypeOf(dynamodb.QueryInput{}): {
		"ExclusiveStartKey":            {Kind: FlagCustomFunc, CustomFunc: decodeDynamoDBJSON},
		fieldExpressionAttributeValues: {Kind: FlagCustomFunc, CustomFunc: decodeDynamoDBJSON},
	},
	reflect.TypeOf(dynamodb.ScanInput{}): {
		"ExclusiveStartKey":            {Kind: FlagCustomFunc, CustomFunc: decodeDynamoDBJSON},
		fieldExpressionAttributeValues: {Kind: FlagCustomFunc, CustomFunc: decodeDynamoDBJSON},
	},
}

// skipAutoGeneration lists, per kumo service name, the SDK action names that
// must never be auto-generated because a hand-written
// cli/{service}_overrides.go implementation exists (or will exist) instead.
var skipAutoGeneration = map[string][]string{
	// kms Sign/Verify operate on raw message bytes and need bespoke
	// base64/raw-bytes handling that the generic field-kind rules don't cover.
	serviceKMS: {"Sign", "Verify"},
	// kinesis PutRecords takes its records as the AWS CLI does, as a JSON list
	// too. SubscribeToShard answers with an event stream, which a generated
	// command cannot print; the AWS CLI has no such command either.
	serviceKinesis: {"PutRecords", "SubscribeToShard"},
}

// ignoredBackCompatFlags lists, per kumo service and SDK action name, Input
// fields the generator intentionally does not expose as flags, to preserve
// existing hand-written CLI behavior once a service migrates to generated
// commands.
var ignoredBackCompatFlags = map[string]map[string][]string{}

// overrideServices lists kumo service names whose generated parent command
// must also call {CLIName}OverrideCommands() (implemented in a hand-written
// cli/{service}_overrides.go) to add commands the generator cannot produce.
var overrideServices = map[string]bool{
	"ecr":          true,
	"s3":           true,
	"s3api":        true,
	serviceKMS:     true,
	serviceKinesis: true,
}

// suppressOutputPrint lists, per kumo service and SDK action name, actions
// whose generated command must not print the response body even though the
// Output type has content, to preserve existing hand-written CLI behavior
// (e.g. dynamodb's hand-written update-time-to-live never printed output).
var suppressOutputPrint = map[string][]string{
	"dynamodb": {"UpdateTimeToLive"},
}

// isOutputPrintSuppressed reports whether the generated command for
// serviceName's action must not print its response, regardless of what
// hasOutputContent(action.OutputType) would otherwise decide.
func isOutputPrintSuppressed(serviceName, action string) bool {
	for _, a := range suppressOutputPrint[serviceName] {
		if a == action {
			return true
		}
	}

	return false
}

// isSkippedAction reports whether action has been manually overridden for
// serviceName and must not be auto-generated.
func isSkippedAction(serviceName, action string) bool {
	for _, a := range skipAutoGeneration[serviceName] {
		if strings.EqualFold(a, action) {
			return true
		}
	}

	return false
}

// isIgnoredBackCompatFlag reports whether fieldName should be omitted from
// the generated flags for serviceName's action, to preserve existing
// hand-written CLI behavior.
func isIgnoredBackCompatFlag(serviceName, action, fieldName string) bool {
	for _, f := range ignoredBackCompatFlags[serviceName][action] {
		if f == fieldName {
			return true
		}
	}

	return false
}

// flagNameOverrides overrides the derived kebab-case flag name for specific
// fields, keyed by kumo service name, then SDK action name, then Go field
// name. It exists for cases where the auto-derived name collides with a
// root-level persistent flag (e.g. sfn's SendTaskSuccess.Output field would
// otherwise become --output, colliding with the global --output format
// flag); the AWS CLI's own name for that flag, --task-output, is used
// instead (see
// https://docs.aws.amazon.com/cli/latest/reference/stepfunctions/send-task-success.html).
var flagNameOverrides = map[string]map[string]map[string]string{
	"states": {
		"SendTaskSuccess": {"Output": "task-output"},
	},
}

// overriddenFlagName returns the overridden flag name for serviceName's
// action/fieldName, or defaultName when no override exists.
func overriddenFlagName(serviceName, action, fieldName, defaultName string) string {
	if name, ok := flagNameOverrides[serviceName][action][fieldName]; ok {
		return name
	}

	return defaultName
}
