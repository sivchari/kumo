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

// Limits of a PutEvents request.
const (
	// maxEntries is the largest number of entries in a request.
	maxEntries = 10
	// maxRequestSize is the largest size of all entries together. The user
	// guide asks for less than 1 MB and also lets one event use the full 1 MB.
	maxRequestSize = 1 << 20
	// timeSize is what a specified Time counts towards the size of an entry.
	timeSize = 14
)

// entrySize returns the size of an entry as EventBridge calculates it.
func entrySize(entry *PutEventsRequestEntry) int {
	size := len(entry.Source) + len(entry.DetailType) + len(entry.Detail)
	if entry.Time != nil {
		size += timeSize
	}

	for _, resource := range entry.Resources {
		size += len(resource)
	}

	return size
}

// checkEntries fails a whole PutEvents request that does not have 1 to 10
// entries of at most 1 MB together, or in which no entry has every required
// property.
func checkEntries(entries []PutEventsRequestEntry) error {
	size := 0
	for i := range entries {
		size += entrySize(&entries[i])
	}

	complete := func(entry PutEventsRequestEntry) bool { return missingProperty(&entry) == "" }

	var message string

	switch {
	case len(entries) == 0 || len(entries) > maxEntries:
		message = "Entries must have at least 1 and at most 10 members"
	case size > maxRequestSize:
		message = "Total size of the entries in the request is over the limit."
	case !slices.ContainsFunc(entries, complete):
		message = "Source, DetailType and Detail are required in a PutEvents entry"
	default:
		return nil
	}

	return &ServiceError{Code: errInvalidParameter, Message: message}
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
