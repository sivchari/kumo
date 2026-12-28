package sqs

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
)

// The rules below judge what a client sends. What other services deliver to a
// queue passes through the storage alone and is not held to them.

const maxMessageAttributeNameLength = 256

// The data types of message attributes; each takes a ".label" suffix.
const (
	dataTypeNumber = "Number"
	dataTypeBinary = "Binary"
)

const allowedCharacters = "#x9 | #xA | #xD | [#x20-#xD7FF] | [#xE000-#xFFFD] | [#x10000-#x10FFFF]"

var (
	attributeNamePattern = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)
	decimalPattern       = regexp.MustCompile(`^[+-]?(\d+(\.\d*)?|\.\d+)([eE][+-]?\d+)?$`)

	// A group or deduplication ID is ASCII letters, digits and punctuation.
	messageTokenPattern = regexp.MustCompile(`^[[:graph:]]{1,128}$`)
)

// validateMessage refuses a message whose body, attributes, group ID or
// deduplication ID SQS does not take. An empty ID stands for none.
func validateMessage(body string, attrs map[string]MessageAttributeValue, groupID, deduplicationID string) error {
	if r, ok := forbiddenCharacter(body); ok {
		return &QueueError{
			Code:    errCodeInvalidMessageContents,
			Message: fmt.Sprintf("Invalid binary character '#x%X' was found in the message body, the set of allowed characters is %s", r, allowedCharacters),
		}
	}

	// Sorted, so a message with several faults is always refused for the same one.
	for _, name := range slices.Sorted(maps.Keys(attrs)) {
		if err := validateMessageAttribute(name, attrs[name]); err != nil {
			return err
		}
	}

	if err := validateMessageToken("MessageGroupId", groupID); err != nil {
		return err
	}

	return validateMessageToken("MessageDeduplicationId", deduplicationID)
}

// forbiddenCharacter returns the first character of s outside the set SQS takes.
func forbiddenCharacter(s string) (rune, bool) {
	for _, r := range s {
		if r == '\t' || r == '\n' || r == '\r' || (r >= 0x20 && r <= 0xD7FF) || (r >= 0xE000 && r <= 0xFFFD) || r >= 0x10000 {
			continue
		}

		return r, true
	}

	return 0, false
}

func validateMessageToken(parameter, value string) error {
	if value == "" || messageTokenPattern.MatchString(value) {
		return nil
	}

	return invalidParameterError("Value %s for parameter %s is invalid. Reason: %s can only include alphanumeric and punctuation characters. 1 to 128 in length.", value, parameter, parameter)
}

func validateMessageAttribute(name string, attr MessageAttributeValue) error {
	if err := validateMessageAttributeName(name); err != nil {
		return err
	}

	logicalType, _, _ := strings.Cut(attr.DataType, ".")

	var empty bool

	switch logicalType {
	case dataTypeString, dataTypeNumber:
		empty = attr.StringValue == ""
	case dataTypeBinary:
		empty = len(attr.BinaryValue) == 0
	default:
		return invalidParameterError("The type of message (user) attribute '%s' is invalid. You must use only the following supported type prefixes: Binary, Number, String.", name)
	}

	if empty {
		return invalidParameterError("Message (user) attribute '%s' must contain a non-empty value of type '%s'.", name, attr.DataType)
	}

	if logicalType == dataTypeNumber && !decimalPattern.MatchString(attr.StringValue) {
		return invalidParameterError("Can't cast the value of message (user) attribute '%s' to a number.", name)
	}

	if r, ok := forbiddenCharacter(attr.StringValue); ok {
		return invalidParameterError("Message (user) attribute '%s' value contains invalid binary character '#x%X'. You must use only the following supported characters: %s.", name, r, allowedCharacters)
	}

	return nil
}

func validateMessageAttributeName(name string) error {
	lower := strings.ToLower(name)

	switch {
	case name == "":
		return invalidParameterError("The request must contain non-empty message attribute names.")
	case len(name) > maxMessageAttributeNameLength:
		return invalidParameterError("Message (user) attribute name must be shorter than %d bytes.", maxMessageAttributeNameLength)
	case strings.HasPrefix(lower, "aws.") || strings.HasPrefix(lower, "amazon."):
		return invalidParameterError("You can't use message attribute names beginning with 'AWS.' or 'Amazon'. These strings are reserved for internal use.")
	case !attributeNamePattern.MatchString(name):
		return invalidParameterError("Message (user) attribute name can use only alphanumeric characters, hyphens (-), underscores (_), or periods (.).")
	case strings.HasPrefix(name, "."), strings.HasSuffix(name, "."), strings.Contains(name, ".."):
		return invalidParameterError("Message (user) attribute name must not begin or end with '.' or have successive '.' characters.")
	}

	return nil
}

func invalidParameterError(format string, args ...any) *QueueError {
	return &QueueError{Code: errCodeInvalidParameterValue, Message: fmt.Sprintf(format, args...)}
}
