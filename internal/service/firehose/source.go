package firehose

import (
	"log/slog"
	"strings"
	"time"
)

const startMember = "DeliveryStartTimestamp"

// sourceKind is a source of the API.
type sourceKind struct {
	streamType DeliveryStreamType
	// name starts the members that carry the source.
	name string
	// timed marks a source whose description says from when it is read.
	timed bool
}

var sourceKinds = []sourceKind{
	{DeliveryStreamTypeDirectPut, "DirectPut", false},
	{DeliveryStreamTypeKinesisStreamAsSource, "KinesisStream", true},
	{DeliveryStreamTypeMSKAsSource, "MSK", true},
	{DeliveryStreamTypeDatabaseAsSource, "Database", false},
}

// sourceOf returns the type of a new stream and the description of its source,
// which is nil for a stream without one. A stream of no declared type has the
// type of the source that it is given. As AWS does, it ignores a source that is
// not of the declared type.
func sourceOf(input *CreateDeliveryStreamInput, now time.Time) (DeliveryStreamType, settings, error) {
	declared := DeliveryStreamType(input.DeliveryStreamType)

	var (
		chosen      []sourceKind
		description settings
		ignored     []string
	)

	for _, kind := range sourceKinds {
		config, ok := input.Members[kind.name+"SourceConfiguration"].(settings)

		switch {
		case !ok:
		case declared == "" || declared == kind.streamType:
			chosen = append(chosen, kind)
			description = cloneSettings(config)
		default:
			ignored = append(ignored, kind.name)
		}
	}

	if len(chosen) > 1 {
		return "", nil, &Error{Code: errInvalidArgument, Message: "Only one source can be specified"}
	}

	if len(ignored) > 0 {
		slog.Warn("firehose: ignoring the source that is not of the type of the stream",
			"deliveryStream", input.DeliveryStreamName, "source", strings.Join(ignored, ", "))
	}

	if len(chosen) == 0 {
		if declared != "" && declared != DeliveryStreamTypeDirectPut {
			return "", nil, &Error{
				Code:    errInvalidArgument,
				Message: "The source of a " + string(declared) + " delivery stream is required",
			}
		}

		return DeliveryStreamTypeDirectPut, nil, nil
	}

	kind := chosen[0]
	if kind.timed {
		description[startMember] = epochSeconds(now)
	}

	if kind.streamType == DeliveryStreamTypeMSKAsSource || kind.streamType == DeliveryStreamTypeDatabaseAsSource {
		slog.Warn("firehose: nothing is read from this source",
			"deliveryStream", input.DeliveryStreamName, "source", kind.name)
	}

	return kind.streamType, settings{kind.name + "SourceDescription": description}, nil
}

// restoreSource brings a source that an earlier version stored, whose start time
// is a string, to the form of this one.
func restoreSource(source settings) {
	for _, value := range source {
		description, _ := value.(settings)

		text, ok := description[startMember].(string)
		if !ok {
			continue
		}

		if start, err := time.Parse(time.RFC3339Nano, text); err == nil {
			description[startMember] = epochSeconds(start)
		} else {
			delete(description, startMember)
		}
	}
}

// epochSeconds is a time as the wire format has it, to the millisecond.
func epochSeconds(t time.Time) float64 {
	return float64(t.UnixMilli()) / 1000
}
