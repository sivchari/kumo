package firehose

import (
	"log/slog"
	"maps"
	"reflect"
	"slices"

	sdk "github.com/aws/aws-sdk-go-v2/service/firehose"
	"github.com/aws/aws-sdk-go-v2/service/firehose/types"
)

// A destination of the API is named by what the members that carry it start
// with, such as Splunk for SplunkDestinationConfiguration. The S3 destination is
// kept as an extended S3 destination, of which it is the deprecated form.
const (
	kindS3                      = "S3"
	kindExtendedS3              = "ExtendedS3"
	kindRedshift                = "Redshift"
	kindElasticsearch           = "Elasticsearch"
	kindOpenSearch              = "Amazonopensearchservice"
	kindOpenSearchServerless    = "AmazonOpenSearchServerless"
	kindSplunk                  = "Splunk"
	kindHTTPEndpoint            = "HttpEndpoint"
	kindSnowflake               = "Snowflake"
	kindIceberg                 = "Iceberg"
	destinationIDMember         = "DestinationId"
	configurationSuffix         = "DestinationConfiguration"
	updateSuffix                = "DestinationUpdate"
	descriptionSuffix           = "DestinationDescription"
	s3DescriptionMember         = kindS3 + descriptionSuffix
	extendedS3DescriptionMember = kindExtendedS3 + descriptionSuffix
	s3BackupMember              = "S3BackupDescription"
	backupModeMember            = "S3BackupMode"
	bufferingMember             = "BufferingHints"
)

var destinationKinds = []string{
	kindExtendedS3, kindS3, kindRedshift, kindElasticsearch, kindOpenSearch,
	kindOpenSearchServerless, kindSplunk, kindHTTPEndpoint, kindSnowflake, kindIceberg,
}

// requestedDestination returns the one destination that a request carries in the
// members with the suffix.
func requestedDestination(members settings, suffix string) (string, settings, error) {
	var (
		kinds  []string
		change settings
	)

	for _, kind := range destinationKinds {
		if value, ok := members[kind+suffix].(settings); ok {
			kinds = append(kinds, kind)
			change = value
		}
	}

	if len(kinds) != 1 {
		return "", nil, &Error{Code: errInvalidArgument, Message: "Exactly one destination must be specified"}
	}

	if kinds[0] == kindS3 {
		return kindExtendedS3, change, nil
	}

	return kinds[0], change, nil
}

// kindOf returns the kind of a stored destination, which is empty for one that
// an earlier version stored without settings.
func kindOf(destination settings) string {
	for _, kind := range destinationKinds {
		if _, ok := destination[kind+descriptionSuffix]; ok {
			return kind
		}
	}

	return ""
}

// serviceOf groups the kinds between which a destination cannot be switched with
// any other kind.
func serviceOf(kind string) string {
	switch kind {
	case kindElasticsearch, kindOpenSearch:
		return kindOpenSearch
	case kindOpenSearchServerless:
		return kindOpenSearchServerless
	default:
		return ""
	}
}

// updatedDestination returns current changed by the configuration or update of
// a destination of the kind. A destination of the same kind keeps what change
// leaves out; one of another kind is made of change alone.
func updatedDestination(current settings, kind string, change settings) (settings, error) {
	currentKind := kindOf(current)
	if currentKind != "" && serviceOf(currentKind) != serviceOf(kind) {
		return nil, &Error{
			Code:    errInvalidArgument,
			Message: "Switching between Amazon OpenSearch Service and other services is not supported",
		}
	}

	description := settings{}

	if currentKind == kind {
		stored, _ := current[kind+descriptionSuffix].(settings)
		description = cloneSettings(stored)
	}

	apply(description, cloneSettings(change))
	fillDefaults(description, defaultsOf(kind))

	if currentKind != kind {
		if err := requireDescribed(description, kind); err != nil {
			return nil, err
		}
	}

	if err := requireBehind(description); err != nil {
		return nil, err
	}

	if err := checkPrefixes(description); err != nil {
		return nil, err
	}

	if _, ok := description[s3BackupMember]; !ok && description[backupModeMember] == string(types.S3BackupModeEnabled) {
		return nil, &Error{Code: errInvalidArgument, Message: "An S3 backup needs the configuration of its destination"}
	}

	return settings{destinationIDMember: current[destinationIDMember], kind + descriptionSuffix: description}, nil
}

// apply writes the members of a configuration or an update over a description.
func apply(description, change settings) {
	for name, value := range change {
		switch name {
		case s3ConfigurationMember, "S3Update":
			merge(description, s3DescriptionMember, value)
		case "S3BackupConfiguration", "S3BackupUpdate":
			merge(description, s3BackupMember, value)
		case "EndpointConfiguration":
			merge(description, name, value)
		case "VpcConfiguration":
			description["VpcConfigurationDescription"] = value
		default:
			description[name] = value
		}
	}
}

// merge writes the members of change into the structure that description holds
// as name.
func merge(description settings, name string, change any) {
	inner, ok := description[name].(settings)
	if !ok {
		inner = settings{}
		description[name] = inner
	}

	members, _ := change.(settings)
	maps.Copy(inner, members)
}

// requireDescribed checks that a new destination of the kind, made by an update,
// has what its configuration requires.
func requireDescribed(description settings, kind string) error {
	field, ok := reflect.TypeFor[sdk.CreateDeliveryStreamInput]().FieldByName(kind + configurationSuffix)
	if !ok {
		return nil
	}

	required := slices.Clone(requiredMembers[field.Type.Elem()])

	for i, name := range required {
		if name == s3ConfigurationMember {
			required[i] = s3DescriptionMember
		}
	}

	for _, name := range required {
		if _, ok := description[name]; !ok {
			return &Error{Code: errInvalidArgument, Message: name + " is required when the destination changes"}
		}
	}

	return nil
}

// requireBehind checks that the S3 destinations behind a destination, which an
// update may have made, have what an S3 destination requires.
func requireBehind(description settings) error {
	for _, member := range []string{s3DescriptionMember, s3BackupMember} {
		behind, ok := description[member].(settings)
		if !ok {
			continue
		}

		for _, name := range requiredMembers[reflect.TypeFor[types.S3DestinationConfiguration]()] {
			if _, ok := behind[name]; !ok {
				return &Error{Code: errInvalidArgument, Message: member + "." + name + " is required"}
			}
		}
	}

	return nil
}

// checkPrefixes checks the custom prefixes of every S3 location of a
// destination.
func checkPrefixes(description settings) error {
	behind, _ := description[s3DescriptionMember].(settings)
	backup, _ := description[s3BackupMember].(settings)

	for _, location := range []settings{description, behind, backup} {
		prefix, _ := location["Prefix"].(string)
		errorOutputPrefix, _ := location["ErrorOutputPrefix"].(string)

		if problem := prefixProblem(prefix, errorOutputPrefix); problem != "" {
			return &Error{Code: errInvalidArgument, Message: problem}
		}
	}

	return nil
}

func hintsOf(size, interval int) settings {
	return settings{"SizeInMBs": size, "IntervalInSeconds": interval}
}

// s3Defaults are the documented defaults of an S3 destination, also of one that
// is behind another destination.
func s3Defaults() settings {
	return settings{
		bufferingMember:           hintsOf(5, 300),
		"CompressionFormat":       string(types.CompressionFormatUncompressed),
		"EncryptionConfiguration": settings{"NoEncryptionConfig": string(types.NoEncryptionConfigNoEncryption)},
	}
}

// defaultsOf returns the documented defaults of a destination.
func defaultsOf(kind string) settings {
	const (
		failedDocuments = string(types.AmazonopensearchserviceS3BackupModeFailedDocumentsOnly)
		indexRotation   = string(types.AmazonopensearchserviceIndexRotationPeriodOneDay)
	)

	switch kind {
	case kindExtendedS3:
		defaults := s3Defaults()
		defaults[backupModeMember] = string(types.S3BackupModeDisabled)
		defaults["CustomTimeZone"] = "UTC"

		return defaults
	case kindRedshift:
		return settings{"RetryOptions": settings{"DurationInSeconds": 3600}}
	case kindElasticsearch, kindOpenSearch:
		return settings{bufferingMember: hintsOf(5, 300), backupModeMember: failedDocuments, "IndexRotationPeriod": indexRotation}
	case kindOpenSearchServerless:
		return settings{bufferingMember: hintsOf(5, 300), backupModeMember: failedDocuments}
	case kindSplunk:
		return settings{bufferingMember: hintsOf(5, 60), backupModeMember: string(types.SplunkS3BackupModeFailedEventsOnly)}
	case kindSnowflake:
		return settings{bufferingMember: hintsOf(128, 0)}
	default:
		return settings{bufferingMember: hintsOf(5, 300)}
	}
}

// fillDefaults adds the defaults that description leaves out.
func fillDefaults(description, defaults settings) {
	for name, value := range defaults {
		current, ok := description[name]
		if !ok {
			description[name] = value

			continue
		}

		// A size may be given without an interval, and the other way around.
		if hints, isHints := current.(settings); isHints && name == bufferingMember {
			standard, _ := value.(settings)
			fillDefaults(hints, standard)
		}
	}

	for _, name := range []string{s3DescriptionMember, s3BackupMember} {
		if behind, ok := description[name].(settings); ok {
			fillDefaults(behind, s3Defaults())
		}
	}
}

// restoreDestination brings a destination that an earlier version stored to the
// form of this one: it kept S3 and extended S3 apart, and no defaults.
func restoreDestination(destination settings) settings {
	s3, isS3 := destination[s3DescriptionMember].(settings)
	extended, isExtended := destination[extendedS3DescriptionMember].(settings)

	if !isS3 && !isExtended {
		return destination
	}

	if s3 == nil {
		s3 = settings{}
	}

	// An update of the other member left the ARNs that it did not name empty.
	for name, value := range extended {
		if value != "" {
			s3[name] = value
		}
	}

	fillDefaults(s3, defaultsOf(kindExtendedS3))

	return settings{destinationIDMember: destination[destinationIDMember], extendedS3DescriptionMember: s3}
}

// describeDestination returns a copy of a stored destination as
// DescribeDeliveryStream shows it: without the secrets, and an S3 destination
// under both of its members.
func describeDestination(stored settings) settings {
	shown := cloneSettings(stored)

	for _, kind := range destinationKinds {
		description, ok := shown[kind+descriptionSuffix].(settings)
		if !ok {
			continue
		}

		delete(description, "Password")
		delete(description, "KeyPassphrase")
		delete(description, "PrivateKey")

		if endpoint, ok := description["EndpointConfiguration"].(settings); ok {
			delete(endpoint, "AccessKey")
		}
	}

	if extended, ok := shown[extendedS3DescriptionMember].(settings); ok {
		shape := reflect.TypeFor[types.S3DestinationDescription]()
		s3 := settings{}

		for name, value := range extended {
			if _, ok := shape.FieldByName(name); ok {
				s3[name] = value
			}
		}

		shown[s3DescriptionMember] = s3
	}

	return shown
}

// warnUndelivered says what kumo keeps of a destination without carrying it
// out.
func warnUndelivered(stream, kind string, destination settings) {
	if kind != kindExtendedS3 {
		slog.Warn("firehose: nothing is delivered to this destination", "deliveryStream", stream, "destination", kind)

		return
	}

	description, _ := destination[kind+descriptionSuffix].(settings)

	for _, member := range []string{"DynamicPartitioningConfiguration", "DataFormatConversionConfiguration"} {
		feature, ok := description[member].(settings)
		if !ok {
			continue
		}

		if enabled, set := feature[enabledMember].(bool); !set || enabled {
			slog.Warn("firehose: records are delivered without this feature", "deliveryStream", stream, "feature", member)
		}
	}

	var configuration types.ProcessingConfiguration
	if decodeSettings(description["ProcessingConfiguration"], &configuration) {
		warnProcessors(stream, processorsOf(&configuration))
	}
}

func cloneSettings(original settings) settings {
	if original == nil {
		return nil
	}

	copied := make(settings, len(original))
	for name, value := range original {
		copied[name] = cloneValue(value)
	}

	return copied
}

func cloneValue(value any) any {
	switch value := value.(type) {
	case settings:
		return cloneSettings(value)
	case []any:
		copied := make([]any, len(value))
		for i, element := range value {
			copied[i] = cloneValue(element)
		}

		return copied
	default:
		return value
	}
}
