package sns

import (
	"encoding/json"
	"maps"
	"slices"
	"strconv"
	"strings"
)

// minMaxMessageBytes is the smallest MaximumMessageSize a topic can be given.
const minMaxMessageBytes = 1024

// attributeRule checks a value of an attribute and returns the form it is
// stored in.
type attributeRule func(value string) (string, bool)

// topicAttributeRules are the attributes a topic can be given.
// See https://docs.aws.amazon.com/sns/latest/api/API_SetTopicAttributes.html
var topicAttributeRules = map[string]attributeRule{
	"ApplicationFailureFeedbackRoleArn":    anyValue,
	"ApplicationSuccessFeedbackRoleArn":    anyValue,
	"ApplicationSuccessFeedbackSampleRate": numberBetween(0, maxSampleRate),
	"ArchivePolicy":                        anyValue,
	attrContentDedup:                       booleanValue,
	attrDeliveryPolicy:                     jsonObjectValue,
	attrDisplayName:                        anyValue,
	attrFifoThroughputScope:                oneOfValues("Topic", fifoScopeMessageGroup),
	attrFifoTopic:                          booleanValue,
	"FirehoseFailureFeedbackRoleArn":       anyValue,
	"FirehoseSuccessFeedbackRoleArn":       anyValue,
	"FirehoseSuccessFeedbackSampleRate":    numberBetween(0, maxSampleRate),
	"HTTPFailureFeedbackRoleArn":           anyValue,
	"HTTPSuccessFeedbackRoleArn":           anyValue,
	"HTTPSuccessFeedbackSampleRate":        numberBetween(0, maxSampleRate),
	"KmsMasterKeyId":                       anyValue,
	"LambdaFailureFeedbackRoleArn":         anyValue,
	"LambdaSuccessFeedbackRoleArn":         anyValue,
	"LambdaSuccessFeedbackSampleRate":      numberBetween(0, maxSampleRate),
	attrMaximumMessageSize:                 numberBetween(minMaxMessageBytes, ceilingMaxMessageBytes),
	attrPolicy:                             anyValue,
	attrSignatureVersion:                   oneOfValues("1", "2"),
	"SQSFailureFeedbackRoleArn":            anyValue,
	"SQSSuccessFeedbackRoleArn":            anyValue,
	"SQSSuccessFeedbackSampleRate":         numberBetween(0, maxSampleRate),
	attrTracingConfig:                      oneOfValues(tracingPassThrough, "Active"),
}

// subscriptionAttributeRules are the attributes a subscription can be given.
// The filter and redrive policies have checks of their own.
// See https://docs.aws.amazon.com/sns/latest/api/API_Subscribe.html
var subscriptionAttributeRules = map[string]attributeRule{
	attrDeliveryPolicy:                 jsonObjectValue,
	subscriptionAttrFilterPolicy:       anyValue,
	subscriptionAttrFilterPolicyScope:  anyValue,
	subscriptionAttrRawMessageDelivery: booleanValue,
	subscriptionAttrRedrivePolicy:      anyValue,
	"ReplayPolicy":                     anyValue,
	"SubscriptionRoleArn":              anyValue,
}

// checkAttributes refuses attributes that rules does not name or allow, and
// rewrites each value to the form it is stored in.
func checkAttributes(rules map[string]attributeRule, attributes map[string]string) error {
	for _, name := range slices.Sorted(maps.Keys(attributes)) {
		rule, known := rules[name]
		if !known {
			return &TopicError{Code: errInvalidParameter, Message: "Invalid parameter: " + inAttributesMember + "Unknown attribute " + name}
		}

		stored, err := storedAttributeValue(rule, inAttributesMember, name, attributes[name])
		if err != nil {
			return err
		}

		attributes[name] = stored
	}

	return nil
}

// checkAttribute is checkAttributes for the one attribute a request names. It
// returns the value to store.
func checkAttribute(rules map[string]attributeRule, name, value string) (string, error) {
	rule, known := rules[name]
	if !known {
		return "", &TopicError{Code: errInvalidParameter, Message: "Invalid parameter: AttributeName"}
	}

	return storedAttributeValue(rule, namedAttribute, name, value)
}

// storedAttributeValue applies rule to value. An empty value, which takes an
// attribute back, is always allowed.
func storedAttributeValue(rule attributeRule, member, name, value string) (string, error) {
	if value == "" {
		return value, nil
	}

	stored, ok := rule(value)
	if !ok {
		return "", &TopicError{Code: errInvalidParameter, Message: "Invalid parameter: " + member + name + ": Invalid value [" + value + "]"}
	}

	return stored, nil
}

func anyValue(value string) (string, bool) { return value, true }

// booleanValue takes "true" and "false" in any case.
func booleanValue(value string) (string, bool) {
	lower := strings.ToLower(value)

	return lower, lower == attrValueTrue || lower == attrValueFalse
}

func jsonObjectValue(value string) (string, bool) {
	var object map[string]any

	return value, json.Unmarshal([]byte(value), &object) == nil && object != nil
}

func numberBetween(lowest, highest int) attributeRule {
	return func(value string) (string, bool) {
		n, err := strconv.Atoi(value)

		return value, err == nil && n >= lowest && n <= highest
	}
}

func oneOfValues(allowed ...string) attributeRule {
	return func(value string) (string, bool) { return value, slices.Contains(allowed, value) }
}
