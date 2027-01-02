package firehose

import (
	"fmt"
	"maps"
	"math"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/aws/aws-sdk-go-v2/service/firehose/types"
)

// Names of members that several structures have.
const (
	roleMember            = "RoleARN"
	bucketMember          = "BucketARN"
	s3ConfigurationMember = "S3Configuration"
	indexMember           = "IndexName"
	enabledMember         = "Enabled"
)

// requiredMembers are the members that the validators of the AWS SDK require.
var requiredMembers = map[reflect.Type][]string{
	reflect.TypeFor[types.S3DestinationConfiguration]():                         {roleMember, bucketMember},
	reflect.TypeFor[types.ExtendedS3DestinationConfiguration]():                 {roleMember, bucketMember},
	reflect.TypeFor[types.RedshiftDestinationConfiguration]():                   {roleMember, "ClusterJDBCURL", "CopyCommand", s3ConfigurationMember},
	reflect.TypeFor[types.ElasticsearchDestinationConfiguration]():              {roleMember, indexMember, s3ConfigurationMember},
	reflect.TypeFor[types.AmazonopensearchserviceDestinationConfiguration]():    {roleMember, indexMember, s3ConfigurationMember},
	reflect.TypeFor[types.AmazonOpenSearchServerlessDestinationConfiguration](): {roleMember, indexMember, s3ConfigurationMember},
	reflect.TypeFor[types.SplunkDestinationConfiguration]():                     {"HECEndpoint", "HECEndpointType", s3ConfigurationMember},
	reflect.TypeFor[types.HttpEndpointDestinationConfiguration]():               {"EndpointConfiguration", s3ConfigurationMember},
	reflect.TypeFor[types.SnowflakeDestinationConfiguration]():                  {"AccountUrl", "Database", "Schema", "Table", roleMember, s3ConfigurationMember},
	reflect.TypeFor[types.IcebergDestinationConfiguration]():                    {roleMember, "CatalogConfiguration", s3ConfigurationMember},
	reflect.TypeFor[types.KinesisStreamSourceConfiguration]():                   {"KinesisStreamARN", roleMember},
	reflect.TypeFor[types.MSKSourceConfiguration]():                             {"MSKClusterARN", "TopicName", "AuthenticationConfiguration"},
	reflect.TypeFor[types.DirectPutSourceConfiguration]():                       {"ThroughputHintInMBs"},
	reflect.TypeFor[types.DatabaseSourceConfiguration](): {
		"Type", "Endpoint", "Port", "Databases", "Tables", "SnapshotWatermarkTable",
		"DatabaseSourceAuthenticationConfiguration", "DatabaseSourceVPCConfiguration",
	},
	reflect.TypeFor[types.AuthenticationConfiguration]():                {roleMember, "Connectivity"},
	reflect.TypeFor[types.CopyCommand]():                                {"DataTableName"},
	reflect.TypeFor[types.DatabaseSourceAuthenticationConfiguration]():  {"SecretsManagerConfiguration"},
	reflect.TypeFor[types.DatabaseSourceVPCConfiguration]():             {"VpcEndpointServiceName"},
	reflect.TypeFor[types.DeliveryStreamEncryptionConfigurationInput](): {"KeyType"},
	reflect.TypeFor[types.DestinationTableConfiguration]():              {"DestinationTableName", "DestinationDatabaseName"},
	reflect.TypeFor[types.DocumentIdOptions]():                          {"DefaultDocumentIdFormat"},
	reflect.TypeFor[types.HttpEndpointCommonAttribute]():                {"AttributeName", "AttributeValue"},
	reflect.TypeFor[types.HttpEndpointConfiguration]():                  {"Url"},
	reflect.TypeFor[types.KMSEncryptionConfig]():                        {"AWSKMSKeyARN"},
	reflect.TypeFor[types.PartitionField]():                             {"SourceName"},
	reflect.TypeFor[types.Processor]():                                  {"Type"},
	reflect.TypeFor[types.ProcessorParameter]():                         {"ParameterName", "ParameterValue"},
	reflect.TypeFor[types.SchemaEvolutionConfiguration]():               {enabledMember},
	reflect.TypeFor[types.SecretsManagerConfiguration]():                {enabledMember},
	reflect.TypeFor[types.SnowflakeVpcConfiguration]():                  {"PrivateLinkVpceId"},
	reflect.TypeFor[types.TableCreationConfiguration]():                 {enabledMember},
	reflect.TypeFor[types.Tag]():                                        {"Key"},
	reflect.TypeFor[types.VpcConfiguration]():                           {"SubnetIds", roleMember, "SecurityGroupIds"},
}

// bufferingLimit is the range of a kind of buffering hints. A paired one takes
// its size and its interval only together.
type bufferingLimit struct {
	maxSize, maxInterval float64
	paired               bool
}

var bufferingLimits = map[reflect.Type]bufferingLimit{
	reflect.TypeFor[types.BufferingHints]():                           {128, 900, true},
	reflect.TypeFor[types.HttpEndpointBufferingHints]():               {64, 900, true},
	reflect.TypeFor[types.SplunkBufferingHints]():                     {5, 60, false},
	reflect.TypeFor[types.ElasticsearchBufferingHints]():              {100, 900, false},
	reflect.TypeFor[types.AmazonopensearchserviceBufferingHints]():    {100, 900, false},
	reflect.TypeFor[types.AmazonOpenSearchServerlessBufferingHints](): {100, 900, false},
	reflect.TypeFor[types.SnowflakeBufferingHints]():                  {128, 900, false},
}

// stringLimit is the length, in characters, and the pattern of a string member.
type stringLimit struct {
	min, max int
	pattern  *regexp.Regexp
	// reserved is a prefix that only AWS may use.
	reserved string
}

// allows reports whether text is of the pattern and does not start as AWS's own.
func (l stringLimit) allows(text string) bool {
	return (l.pattern == nil || l.pattern.MatchString(text)) &&
		(l.reserved == "" || !strings.HasPrefix(text, l.reserved))
}

// expression is the pattern as the model of the API writes it.
func (l stringLimit) expression() string {
	if l.reserved == "" {
		return l.pattern.String()
	}

	return "^(?!" + l.reserved + ")" + strings.TrimPrefix(l.pattern.String(), "^")
}

var (
	tagPattern  = regexp.MustCompile(`^[\p{L}\p{Z}\p{N}_.:/=+\-@%]*$`)
	rolePattern = regexp.MustCompile(`^arn:.*:iam::\d{12}:role/[a-zA-Z0-9+=,.@\-_/]+$`)
	keyPattern  = regexp.MustCompile(`^arn:.*:kms:[a-zA-Z0-9\-]+:\d{12}:key/[a-zA-Z0-9+=,.@\-_/]+$`)
)

// stringLimits are the limits of the string members, by the name of the member.
var stringLimits = map[string]stringLimit{
	"DeliveryStreamName": {min: 1, max: 64, pattern: regexp.MustCompile(`^[a-zA-Z0-9_.-]+$`)},
	bucketMember:         {min: 1, max: 2048, pattern: regexp.MustCompile(`^arn:.*:s3:::[\w.\-]{1,255}$`)},
	roleMember:           {min: 1, max: 512, pattern: rolePattern},
	"KeyARN":             {min: 1, max: 512, pattern: keyPattern},
	"Prefix":             {max: 1024},
	"ErrorOutputPrefix":  {max: 1024},
	"CustomTimeZone":     {max: 50, pattern: regexp.MustCompile(`^$|[a-zA-Z/_]+`)},
	"FileExtension":      {max: 128, pattern: regexp.MustCompile(`^$|^\.[0-9a-z!\-_.*'()]+$`)},
	"Key":                {min: 1, max: 128, pattern: tagPattern, reserved: "aws:"},
	"Value":              {max: 256, pattern: tagPattern},
}

const maxTags = 50

// constraintError is the error for a value that breaks a constraint of the
// model of the API.
func constraintError(value any, path, constraint string) *Error {
	subject := "Value"
	if value != nil {
		subject = fmt.Sprintf("Value '%v'", value)
	}

	return &Error{
		Code: errValidation,
		Message: fmt.Sprintf("1 validation error detected: %s at '%s' failed to satisfy constraint: %s",
			subject, path, constraint),
	}
}

func mismatch(path string) *Error {
	return &Error{Code: errSerialization, Message: path + " is not of the expected type"}
}

// memberPath is the path of a member as the messages of AWS write it.
func memberPath(path, member string) string {
	first, size := utf8.DecodeRuneInString(member)
	member = string(unicode.ToLower(first)) + member[size:]

	if path == "" {
		return member
	}

	return path + "." + member
}

// conform checks that value, decoded from a request, has only the members, types
// and enum values that shape, a type of the AWS SDK, has, and that it keeps to
// their limits. name is the member that holds value. A member that is null is
// removed, as if it had been left out.
func conform(value any, shape reflect.Type, path, name string) error {
	if shape.Kind() == reflect.Pointer {
		shape = shape.Elem()
	}

	switch {
	case shape == reflect.TypeFor[time.Time]():
		return conformScalar(value, reflect.Float64, path)
	case shape.Kind() == reflect.Struct:
		return conformStructure(value, shape, path)
	case shape.Kind() == reflect.Slice:
		return conformList(value, shape, path, name)
	case shape.Kind() == reflect.Map:
		return conformMap(value, shape, path, name)
	case shape.Kind() == reflect.String:
		return conformString(value, shape, path, name)
	default:
		return conformScalar(value, shape.Kind(), path)
	}
}

// conformScalar checks a boolean or a number.
func conformScalar(value any, kind reflect.Kind, path string) error {
	if kind == reflect.Bool {
		if _, ok := value.(bool); !ok {
			return mismatch(path)
		}

		return nil
	}

	number, ok := value.(float64)
	integral := kind == reflect.Int32 || kind == reflect.Int64

	if !ok || integral && (number != math.Trunc(number) || math.Abs(number) > math.MaxInt32) {
		return mismatch(path)
	}

	return nil
}

func conformStructure(value any, shape reflect.Type, path string) error {
	object, ok := value.(settings)
	if !ok {
		return mismatch(path)
	}

	// In order, so that a request is always refused for the same member.
	for _, member := range slices.Sorted(maps.Keys(object)) {
		if object[member] == nil {
			delete(object, member)

			continue
		}

		field, ok := shape.FieldByName(member)
		if !ok || !field.IsExported() {
			return &Error{Code: errInvalidArgument, Message: "Unknown member " + memberPath(path, member)}
		}

		if err := conform(object[member], field.Type, memberPath(path, member), member); err != nil {
			return err
		}
	}

	for _, member := range requiredMembers[shape] {
		if _, ok := object[member]; !ok {
			return constraintError("null", memberPath(path, member), "Member must not be null")
		}
	}

	return conformBuffering(object, shape, path)
}

func conformBuffering(object settings, shape reflect.Type, path string) error {
	limit, ok := bufferingLimits[shape]
	if !ok {
		return nil
	}

	size, hasSize := object["SizeInMBs"].(float64)
	interval, hasInterval := object["IntervalInSeconds"].(float64)

	switch {
	case limit.paired && hasSize != hasInterval:
		return &Error{Code: errInvalidArgument, Message: "SizeInMBs and IntervalInSeconds must be specified together"}
	case hasSize && size < 1:
		return constraintError(size, memberPath(path, "SizeInMBs"), "Member must have value greater than or equal to 1")
	case hasSize && size > limit.maxSize:
		return constraintError(size, memberPath(path, "SizeInMBs"),
			fmt.Sprintf("Member must have value less than or equal to %v", limit.maxSize))
	case hasInterval && interval < 0:
		return constraintError(interval, memberPath(path, "IntervalInSeconds"),
			"Member must have value greater than or equal to 0")
	case hasInterval && interval > limit.maxInterval:
		return constraintError(interval, memberPath(path, "IntervalInSeconds"),
			fmt.Sprintf("Member must have value less than or equal to %v", limit.maxInterval))
	default:
		return nil
	}
}

func conformList(value any, shape reflect.Type, path, name string) error {
	list, ok := value.([]any)
	if !ok {
		return mismatch(path)
	}

	if name == "Tags" {
		if err := checkCount(len(list), maxTags, path); err != nil {
			return err
		}
	}

	for i, element := range list {
		if err := conform(element, shape.Elem(), fmt.Sprintf("%s.%d.member", path, i+1), name); err != nil {
			return err
		}
	}

	return nil
}

// checkCount checks the number of elements of a list that takes 1 to most.
func checkCount(count, most int, path string) error {
	if count < 1 {
		return constraintError(nil, path, "Member must have length greater than or equal to 1")
	}

	if count > most {
		return constraintError(nil, path, fmt.Sprintf("Member must have length less than or equal to %d", most))
	}

	return nil
}

func conformMap(value any, shape reflect.Type, path, name string) error {
	object, ok := value.(settings)
	if !ok {
		return mismatch(path)
	}

	for _, key := range slices.Sorted(maps.Keys(object)) {
		if err := conform(object[key], shape.Elem(), path+"."+key, name); err != nil {
			return err
		}
	}

	return nil
}

func conformString(value any, shape reflect.Type, path, name string) error {
	text, ok := value.(string)
	if !ok {
		return mismatch(path)
	}

	if values := enumValues(shape); values != nil && !slices.Contains(values, text) {
		return constraintError(text, path,
			"Member must satisfy enum value set: ["+strings.Join(values, ", ")+"]")
	}

	limit, ok := stringLimits[name]
	if !ok {
		return nil
	}

	switch length := utf8.RuneCountInString(text); {
	case length < limit.min:
		return constraintError(text, path, fmt.Sprintf("Member must have length greater than or equal to %d", limit.min))
	case length > limit.max:
		return constraintError(text, path, fmt.Sprintf("Member must have length less than or equal to %d", limit.max))
	case !limit.allows(text):
		return constraintError(text, path, "Member must satisfy regular expression pattern: "+limit.expression())
	default:
		return nil
	}
}

// enumValues returns the values of an enum of the AWS SDK, or nil for any other
// string type.
func enumValues(shape reflect.Type) []string {
	method, ok := shape.MethodByName("Values")
	if !ok {
		return nil
	}

	all := reflect.Zero(shape).Method(method.Index).Call(nil)[0]
	values := make([]string, all.Len())

	for i := range values {
		values[i] = all.Index(i).String()
	}

	return values
}
