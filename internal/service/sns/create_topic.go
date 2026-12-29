package sns

import (
	"encoding/json"
	"reflect"
	"slices"
	"strconv"
	"strings"
)

const (
	attrDisplayName         = "DisplayName"
	attrPolicy              = "Policy"
	attrSignatureVersion    = "SignatureVersion"
	attrTracingConfig       = "TracingConfig"
	attrFifoThroughputScope = "FifoThroughputScope"
	tracingPassThrough      = "PassThrough"
)

// checkTopicKind refuses a name and attributes that do not agree on the kind of
// topic: the name of a FIFO topic, and only of one, ends in ".fifo".
// See https://docs.aws.amazon.com/sns/latest/api/API_CreateTopic.html
func checkTopicKind(name string, attributes map[string]string) error {
	fifo := attributes[attrFifoTopic] == attrValueTrue
	if fifo != strings.HasSuffix(name, fifoSuffix) {
		return &TopicError{Code: errInvalidParameter, Message: "Invalid parameter: Topic Name"}
	}

	return checkContentDeduplication(fifo, attributes[attrContentDedup])
}

// checkContentDeduplication refuses to turn content-based deduplication on for
// a topic that is not FIFO.
func checkContentDeduplication(fifo bool, value string) error {
	if !fifo && value == attrValueTrue {
		return &TopicError{Code: errInvalidParameter, Message: "Invalid parameter: " + attrContentDedup + " is only valid for FIFO topics"}
	}

	return nil
}

// checkExistingTopic reports why topic, which has the given tags, cannot be
// returned to a CreateTopic call for its name. Every attribute and tag the call
// names has to match what the topic has; what it leaves out is not compared.
// See https://docs.aws.amazon.com/sns/latest/api/API_CreateTopic.html
func checkExistingTopic(topic *Topic, has []Tag, attributes map[string]string, tags []Tag) error {
	for name, value := range attributes {
		if !sameAttributeValue(value, topicAttribute(topic, name)) {
			return &TopicError{Code: errInvalidParameter, Message: "Invalid parameter: Attributes Reason: Topic already exists with different attributes"}
		}
	}

	for _, tag := range tags {
		if !slices.Contains(has, tag) {
			return &TopicError{Code: errInvalidParameter, Message: "Invalid parameter: Tags Reason: Topic already exists with different tags"}
		}
	}

	return nil
}

// topicAttribute returns the value of an attribute of topic: the one it was
// given, or else the default.
func topicAttribute(topic *Topic, name string) string {
	if name == attrDisplayName {
		return topic.DisplayName
	}

	if value, ok := topic.Attributes[name]; ok {
		return value
	}

	switch name {
	case attrFifoTopic:
		return strconv.FormatBool(strings.HasSuffix(topic.Name, fifoSuffix))
	case attrContentDedup:
		return attrValueFalse
	case attrPolicy:
		return defaultTopicPolicy
	case attrSignatureVersion:
		return signatureVersion
	case attrTracingConfig:
		return tracingPassThrough
	case attrFifoThroughputScope:
		return "Topic"
	case attrMaximumMessageSize:
		return strconv.Itoa(defaultMaxMessageBytes)
	default:
		return ""
	}
}

// sameAttributeValue reports whether two attribute values are the same, taking
// policy documents that only differ in layout for equal.
func sameAttributeValue(a, b string) bool {
	if a == b {
		return true
	}

	var parsedA, parsedB any
	if json.Unmarshal([]byte(a), &parsedA) != nil || json.Unmarshal([]byte(b), &parsedB) != nil {
		return false
	}

	return reflect.DeepEqual(parsedA, parsedB)
}
