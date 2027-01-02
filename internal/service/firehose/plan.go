package firehose

import (
	"encoding/json"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/service/firehose/types"
)

// deliveryPlan is what the delivery of a stream's records needs of its settings.
type deliveryPlan struct {
	stream  string
	arn     string
	version string
	// bucket is the S3 destination.
	bucket s3Location
	// backup keeps the source records, and is nil when they are not backed up.
	backup *s3Location
	// processing is the destination's data processing, in the order given.
	processing []types.Processor
	zone       *time.Location
}

// s3Location is where and how the objects of one S3 destination are written.
type s3Location struct {
	bucket      string
	prefix      string
	errorPrefix string
	compression types.CompressionFormat
	extension   string
	window      bufferWindow
}

// bufferWindow is the size and the age at which buffered records are delivered.
type bufferWindow struct {
	bytes    int
	interval time.Duration
}

// planOf returns how the records of stream are delivered. ok is false for a
// stream of which nothing is delivered.
func planOf(stream *DeliveryStream) (*deliveryPlan, bool) {
	if len(stream.Destinations) == 0 {
		return nil, false
	}

	plan := &deliveryPlan{
		stream:  stream.DeliveryStreamName,
		arn:     stream.DeliveryStreamARN,
		version: stream.VersionID,
		zone:    time.UTC,
	}

	destination := stream.Destinations[0]
	if kindOf(destination) != kindExtendedS3 {
		return nil, false
	}

	ok := plan.toS3(destination[extendedS3DescriptionMember])

	return plan, ok
}

// toS3 fills the plan of an S3 destination from its description.
func (p *deliveryPlan) toS3(stored any) bool {
	var description types.ExtendedS3DestinationDescription
	if !decodeSettings(stored, &description) {
		return false
	}

	if zone, err := time.LoadLocation(deref(description.CustomTimeZone)); err == nil {
		p.zone = zone
	}

	p.bucket = s3Location{
		bucket:      bucketName(deref(description.BucketARN)),
		prefix:      deref(description.Prefix),
		errorPrefix: deref(description.ErrorOutputPrefix),
		compression: description.CompressionFormat,
		extension:   deref(description.FileExtension),
		window:      windowOf(description.BufferingHints),
	}
	p.processing = processorsOf(description.ProcessingConfiguration)

	if description.S3BackupMode == types.S3BackupModeEnabled && description.S3BackupDescription != nil {
		p.backup = locationOf(description.S3BackupDescription)
	}

	return true
}

func locationOf(description *types.S3DestinationDescription) *s3Location {
	return &s3Location{
		bucket:      bucketName(deref(description.BucketARN)),
		prefix:      deref(description.Prefix),
		errorPrefix: deref(description.ErrorOutputPrefix),
		compression: description.CompressionFormat,
		window:      windowOf(description.BufferingHints),
	}
}

// windowOf returns the buffer window of hints. An interval of 0 is one.
func windowOf(hints *types.BufferingHints) bufferWindow {
	window := bufferWindow{bytes: 5 << 20, interval: 300 * time.Second}
	if hints == nil {
		return window
	}

	if hints.SizeInMBs != nil {
		window.bytes = int(*hints.SizeInMBs) << 20
	}

	if hints.IntervalInSeconds != nil {
		window.interval = time.Duration(*hints.IntervalInSeconds) * time.Second
	}

	return window
}

func processorsOf(configuration *types.ProcessingConfiguration) []types.Processor {
	if configuration == nil || configuration.Enabled == nil || !*configuration.Enabled {
		return nil
	}

	return configuration.Processors
}

// decodeSettings reads stored settings into the SDK type that describes them.
func decodeSettings(stored, into any) bool {
	data, err := json.Marshal(stored)

	return err == nil && json.Unmarshal(data, into) == nil
}

func bucketName(arn string) string {
	return arn[strings.LastIndex(arn, ":")+1:]
}

func deref(value *string) string {
	if value == nil {
		return ""
	}

	return *value
}
