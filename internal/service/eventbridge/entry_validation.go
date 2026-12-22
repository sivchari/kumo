package eventbridge

import (
	"encoding/json"
	"slices"
	"strings"
)

// Error codes of a PutEvents entry that EventBridge does not take.
const (
	errCodeInvalidArgument = "InvalidArgument"
	errCodeMalformedDetail = "MalformedDetail"
)

// missingProperty returns the name of the first of Source, DetailType and
// Detail that the entry lacks, or "" when it has all of them.
func missingProperty(entry *PutEventsRequestEntry) string {
	switch {
	case entry.Source == "":
		return "Source"
	case entry.DetailType == "":
		return "DetailType"
	case entry.Detail == "":
		return "Detail"
	}

	return ""
}

// checkEntries fails a whole PutEvents request when none of its entries has
// every required property.
func checkEntries(entries []PutEventsRequestEntry) error {
	complete := func(entry PutEventsRequestEntry) bool { return missingProperty(&entry) == "" }
	if len(entries) == 0 || slices.ContainsFunc(entries, complete) {
		return nil
	}

	return &ServiceError{Code: errInvalidParameter, Message: "Source, DetailType and Detail are required in a PutEvents entry"}
}

// rejectEntry returns the result of an entry that cannot be sent, and nil for
// one that can. Detail has to be a JSON object.
func rejectEntry(entry *PutEventsRequestEntry) *PutEventsResultEntry {
	if name := missingProperty(entry); name != "" {
		return &PutEventsResultEntry{
			ErrorCode:    errCodeInvalidArgument,
			ErrorMessage: "Parameter " + name + " is not valid. Reason: " + name + " is a required argument.",
		}
	}

	// Decoding it would refuse a number too large for a float64.
	object := strings.HasPrefix(strings.TrimLeft(entry.Detail, " \t\r\n"), "{")
	if !object || !json.Valid([]byte(entry.Detail)) {
		return &PutEventsResultEntry{ErrorCode: errCodeMalformedDetail, ErrorMessage: "Detail is malformed."}
	}

	return nil
}
