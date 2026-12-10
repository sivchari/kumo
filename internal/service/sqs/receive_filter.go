package sqs

import (
	"maps"
	"slices"
	"strings"
)

const (
	// attributeNameAll requests every attribute in a ReceiveMessage call.
	attributeNameAll = "All"

	// messageAttributeMatchAll is the alias of attributeNameAll accepted by
	// MessageAttributeNames.
	messageAttributeMatchAll = ".*"

	// messageAttributePrefixSuffix marks a MessageAttributeNames entry as a
	// prefix match, for example "bar.*".
	messageAttributePrefixSuffix = ".*"
)

// attributeFilter selects which attributes a ReceiveMessage response carries.
// It exists only for the API response path; storage keeps the full set.
type attributeFilter struct {
	systemAll bool
	system    map[string]struct{}

	messageAll      bool
	messageExact    map[string]struct{}
	messagePrefixes []string
}

// newAttributeFilter builds the filter for a ReceiveMessage request.
// The deprecated AttributeNames is still honoured and is merged with
// MessageSystemAttributeNames. Unknown system attribute names select nothing
// rather than failing the call, so names such as AWSTraceHeader work as soon as
// a message carries them.
func newAttributeFilter(req *ReceiveMessageRequest) *attributeFilter {
	f := &attributeFilter{
		system:       make(map[string]struct{}),
		messageExact: make(map[string]struct{}),
	}

	for _, name := range slices.Concat(req.AttributeNames, req.MessageSystemAttributeNames) {
		if name == attributeNameAll {
			f.systemAll = true

			continue
		}

		f.system[name] = struct{}{}
	}

	for _, name := range req.MessageAttributeNames {
		switch {
		case name == attributeNameAll || name == messageAttributeMatchAll:
			f.messageAll = true
		case strings.HasSuffix(name, messageAttributePrefixSuffix):
			f.messagePrefixes = append(f.messagePrefixes, strings.TrimSuffix(name, "*"))
		default:
			f.messageExact[name] = struct{}{}
		}
	}

	return f
}

// systemAttributes returns the requested subset of a message's system
// attributes, or nil when none match.
func (f *attributeFilter) systemAttributes(attrs map[string]string) map[string]string {
	if f.systemAll {
		if len(attrs) == 0 {
			return nil
		}

		return maps.Clone(attrs)
	}

	var out map[string]string

	for name := range f.system {
		v, ok := attrs[name]
		if !ok {
			continue
		}

		if out == nil {
			out = make(map[string]string, len(f.system))
		}

		out[name] = v
	}

	return out
}

// messageAttributes returns the requested subset of a message's custom
// attributes, or nil when none match. Names are case-sensitive.
func (f *attributeFilter) messageAttributes(attrs map[string]MessageAttributeValue) map[string]MessageAttributeValue {
	if f.messageAll {
		if len(attrs) == 0 {
			return nil
		}

		return maps.Clone(attrs)
	}

	var out map[string]MessageAttributeValue

	for name, v := range attrs {
		if !f.matchesMessageAttribute(name) {
			continue
		}

		if out == nil {
			out = make(map[string]MessageAttributeValue)
		}

		out[name] = v
	}

	return out
}

func (f *attributeFilter) matchesMessageAttribute(name string) bool {
	if _, ok := f.messageExact[name]; ok {
		return true
	}

	for _, prefix := range f.messagePrefixes {
		if strings.HasPrefix(name, prefix) {
			return true
		}
	}

	return false
}
