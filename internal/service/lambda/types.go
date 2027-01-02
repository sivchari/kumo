// Package lambda provides Lambda service emulation for kumo.
package lambda

import (
	"encoding/json"
	"time"
)

// Function represents a Lambda function.
type Function struct {
	FunctionName     string
	FunctionArn      string
	Runtime          string
	Role             string
	Handler          string
	Description      string
	Timeout          int
	MemorySize       int
	CodeSize         int64
	CodeSha256       string
	Version          string
	LastModified     time.Time
	State            string
	StateReason      string
	StateReasonCode  string
	LastUpdateStatus string
	PackageType      string
	Architectures    []string
	Environment      *Environment
	Code             *FunctionCode
	Tags             map[string]string
	Policy           *ResourcePolicy
	InvokeEndpoint   string // kumo extension: HTTP endpoint to proxy invocations
	RevisionID       string // changes with every update
	CodeGeneration   int    // counts the code updates CodeSha256 cannot show

	// CapacityProviderConfig is set for a function of Lambda Managed Instances.
	CapacityProviderConfig *CapacityProviderConfig

	FunctionSettings
}

// FunctionSettings are the settings of a function that kumo keeps and returns
// without acting on them. A nil one was never given. All are omitted from JSON
// then, which keeps the fingerprint of an already published version.
type FunctionSettings struct {
	// Layers are the ARNs of layer versions.
	Layers            []string           `json:"Layers,omitempty"`
	VPCConfig         *VPCConfig         `json:"VpcConfig,omitempty"`
	TracingConfig     *TracingConfig     `json:"TracingConfig,omitempty"`
	DeadLetterConfig  *DeadLetterConfig  `json:"DeadLetterConfig,omitempty"`
	EphemeralStorage  *EphemeralStorage  `json:"EphemeralStorage,omitempty"`
	LoggingConfig     *LoggingConfig     `json:"LoggingConfig,omitempty"`
	ImageConfig       *ImageConfig       `json:"ImageConfig,omitempty"`
	KMSKeyARN         *string            `json:"KMSKeyArn,omitempty"`
	SnapStart         *SnapStart         `json:"SnapStart,omitempty"`
	FileSystemConfigs []FileSystemConfig `json:"FileSystemConfigs,omitempty"`
}

// FunctionSettingsResponse is how the FunctionSettings of a function are
// returned, with Lambda's defaults for the ones never given.
type FunctionSettingsResponse struct {
	Layers              []Layer              `json:"Layers,omitempty"`
	VPCConfig           *VPCConfigResponse   `json:"VpcConfig,omitempty"`
	TracingConfig       TracingConfig        `json:"TracingConfig"`
	DeadLetterConfig    *DeadLetterConfig    `json:"DeadLetterConfig,omitempty"`
	EphemeralStorage    EphemeralStorage     `json:"EphemeralStorage"`
	LoggingConfig       LoggingConfig        `json:"LoggingConfig"`
	ImageConfigResponse *ImageConfigResponse `json:"ImageConfigResponse,omitempty"`
	KMSKeyARN           string               `json:"KMSKeyArn,omitempty"`
	SnapStart           SnapStartResponse    `json:"SnapStart"`
	FileSystemConfigs   []FileSystemConfig   `json:"FileSystemConfigs,omitempty"`
}

// Layer is a layer version a function uses.
type Layer struct {
	Arn string `json:"Arn"`
}

// VPCConfig is the VPC a function is attached to.
type VPCConfig struct {
	SubnetIDs               []string `json:"SubnetIds,omitempty"`
	SecurityGroupIDs        []string `json:"SecurityGroupIds,omitempty"`
	IPv6AllowedForDualStack *bool    `json:"Ipv6AllowedForDualStack,omitempty"`
}

// VPCConfigResponse is how a VPCConfig is returned.
type VPCConfigResponse struct {
	SubnetIDs               []string `json:"SubnetIds"`
	SecurityGroupIDs        []string `json:"SecurityGroupIds"`
	IPv6AllowedForDualStack bool     `json:"Ipv6AllowedForDualStack"`
}

// TracingConfig is the X-Ray tracing setting of a function.
type TracingConfig struct {
	Mode string `json:"Mode"`
}

// DeadLetterConfig names where failed asynchronous events go.
type DeadLetterConfig struct {
	TargetARN string `json:"TargetArn"`
}

// EphemeralStorage is the size of /tmp in MB.
type EphemeralStorage struct {
	Size int `json:"Size"`
}

// LoggingConfig is where and how a function logs.
type LoggingConfig struct {
	LogFormat           string `json:"LogFormat,omitempty"`
	ApplicationLogLevel string `json:"ApplicationLogLevel,omitempty"`
	SystemLogLevel      string `json:"SystemLogLevel,omitempty"`
	LogGroup            string `json:"LogGroup,omitempty"`
}

// ImageConfig overrides the settings of a container image.
type ImageConfig struct {
	EntryPoint       []string `json:"EntryPoint,omitempty"`
	Command          []string `json:"Command,omitempty"`
	WorkingDirectory string   `json:"WorkingDirectory,omitempty"`
}

// ImageConfigResponse is how an ImageConfig is returned.
type ImageConfigResponse struct {
	ImageConfig *ImageConfig `json:"ImageConfig"`
}

// SnapStart says when Lambda takes a snapshot of a function.
type SnapStart struct {
	ApplyOn string `json:"ApplyOn,omitempty"`
}

// SnapStartResponse is how a SnapStart is returned.
type SnapStartResponse struct {
	ApplyOn            string `json:"ApplyOn"`
	OptimizationStatus string `json:"OptimizationStatus"`
}

// FileSystemConfig mounts a file system in a function.
type FileSystemConfig struct {
	Arn            string `json:"Arn"`
	LocalMountPath string `json:"LocalMountPath"`
}

// FunctionURLConfig is a function URL. A function and each of its aliases have
// at most one, keyed by name or name:alias in storage.
type FunctionURLConfig struct {
	URLID            string           `json:"UrlId"`
	FunctionArn      string           `json:"FunctionArn"`
	FunctionURL      string           `json:"FunctionUrl"`
	AuthType         string           `json:"AuthType"`
	InvokeMode       string           `json:"InvokeMode"`
	Cors             *FunctionURLCORS `json:"Cors,omitempty"`
	CreationTime     time.Time        `json:"CreationTime"`
	LastModifiedTime time.Time        `json:"LastModifiedTime"`
}

// FunctionURLCORS is the cross-origin resource sharing configuration of a
// function URL.
type FunctionURLCORS struct {
	AllowCredentials bool     `json:"AllowCredentials"`
	AllowHeaders     []string `json:"AllowHeaders,omitempty"`
	AllowMethods     []string `json:"AllowMethods,omitempty"`
	AllowOrigins     []string `json:"AllowOrigins,omitempty"`
	ExposeHeaders    []string `json:"ExposeHeaders,omitempty"`
	MaxAge           int      `json:"MaxAge,omitempty"`
}

// FunctionURLConfigSpec is the input of CreateFunctionURLConfig.
type FunctionURLConfigSpec struct {
	AuthType   string
	InvokeMode string
	Cors       *FunctionURLCORS
}

// FunctionURLConfigUpdate carries the fields UpdateFunctionURLConfig changes;
// nil fields are left untouched, Cors is replaced as a whole and ClearCors
// removes it (the API expresses removal as an empty Cors object).
type FunctionURLConfigUpdate struct {
	AuthType   *string
	InvokeMode *string
	Cors       *FunctionURLCORS
	ClearCors  bool
}

// createFunctionURLConfigRequest is the request body for CreateFunctionUrlConfig.
type createFunctionURLConfigRequest struct {
	AuthType   string           `json:"AuthType"`
	Cors       *FunctionURLCORS `json:"Cors,omitempty"`
	InvokeMode string           `json:"InvokeMode,omitempty"`
}

// updateFunctionURLConfigRequest is the request body for UpdateFunctionUrlConfig;
// absent fields keep their value.
type updateFunctionURLConfigRequest struct {
	AuthType   *string          `json:"AuthType,omitempty"`
	Cors       *FunctionURLCORS `json:"Cors,omitempty"`
	InvokeMode *string          `json:"InvokeMode,omitempty"`
}

// functionURLConfigResponse is the wire shape shared by the FunctionUrlConfig
// operations; LastModifiedTime is absent on create.
type functionURLConfigResponse struct {
	AuthType         string           `json:"AuthType"`
	Cors             *FunctionURLCORS `json:"Cors,omitempty"`
	CreationTime     string           `json:"CreationTime"`
	FunctionArn      string           `json:"FunctionArn"`
	FunctionURL      string           `json:"FunctionUrl"`
	InvokeMode       string           `json:"InvokeMode"`
	LastModifiedTime string           `json:"LastModifiedTime,omitempty"`
}

// listFunctionURLConfigsResponse is the response of ListFunctionUrlConfigs.
type listFunctionURLConfigsResponse struct {
	FunctionURLConfigs []functionURLConfigResponse `json:"FunctionUrlConfigs"`
	NextMarker         string                      `json:"NextMarker,omitempty"`
}

// ResourcePolicy represents a Lambda function resource policy.
type ResourcePolicy struct {
	Version    string             `json:"Version"`
	ID         string             `json:"Id"`
	Statements []*PolicyStatement `json:"Statement"`

	// RevisionID is that of what the policy belongs to. GetPolicy fills it in.
	RevisionID string `json:"-"`
}

// PolicyStatement represents a single statement in a resource policy.
type PolicyStatement struct {
	Sid    string `json:"Sid"`
	Effect string `json:"Effect"`
	// Principal is "*" or an object with the key "Service" or "AWS".
	Principal any            `json:"Principal"`
	Action    string         `json:"Action"`
	Resource  string         `json:"Resource"`
	Condition map[string]any `json:"Condition,omitempty"`
}

// Environment represents the function's environment variables.
type Environment struct {
	Variables map[string]string `json:"Variables,omitempty"`
}

// FunctionCode represents the function's code.
type FunctionCode struct {
	ZipFile         []byte `json:"ZipFile,omitempty"`
	S3Bucket        string `json:"S3Bucket,omitempty"`
	S3Key           string `json:"S3Key,omitempty"`
	S3ObjectVersion string `json:"S3ObjectVersion,omitempty"`
	ImageURI        string `json:"ImageURI,omitempty"`
	// ImageDigest is the digest, in hexadecimal, that ECR held for the tag of
	// ImageURI when the code was set. It is empty for an image that kumo does
	// not hold.
	ImageDigest string `json:"ImageDigest,omitempty"`
	// SourceKMSKeyArn encrypts the zip archive. kumo only returns it.
	SourceKMSKeyArn string `json:"SourceKMSKeyArn,omitempty"`
}

// CreateFunctionRequest is the request for CreateFunction.
type CreateFunctionRequest struct {
	FunctionName   string            `json:"FunctionName"`
	Runtime        string            `json:"Runtime,omitempty"`
	Role           string            `json:"Role"`
	Handler        string            `json:"Handler,omitempty"`
	Code           FunctionCode      `json:"Code"`
	Description    string            `json:"Description,omitempty"`
	Timeout        *int              `json:"Timeout,omitempty"` // nil is the default
	MemorySize     *int              `json:"MemorySize,omitempty"`
	Publish        bool              `json:"Publish,omitempty"`
	PublishTo      string            `json:"PublishTo,omitempty"` // refused, as by PublishVersion
	PackageType    string            `json:"PackageType,omitempty"`
	Architectures  []string          `json:"Architectures,omitempty"`
	Environment    *Environment      `json:"Environment,omitempty"`
	Tags           map[string]string `json:"Tags,omitempty"`
	InvokeEndpoint string            `json:"InvokeEndpoint,omitempty"` // kumo extension

	CapacityProviderConfig *CapacityProviderConfig `json:"CapacityProviderConfig,omitempty"`

	FunctionSettings
}

// CapacityProviderConfig makes a function one of Lambda Managed Instances.
// kumo has no capacity providers, so it does not look up the one named.
type CapacityProviderConfig struct {
	LambdaManagedInstancesCapacityProviderConfig *ManagedInstancesCapacityProviderConfig `json:"LambdaManagedInstancesCapacityProviderConfig,omitempty"`
}

// ManagedInstancesCapacityProviderConfig names the capacity provider of a
// function and sizes its execution environments.
type ManagedInstancesCapacityProviderConfig struct {
	CapacityProviderArn                   string   `json:"CapacityProviderArn,omitempty"`
	ExecutionEnvironmentMemoryGiBPerVCpu  *float64 `json:"ExecutionEnvironmentMemoryGiBPerVCpu,omitempty"`
	PerExecutionEnvironmentMaxConcurrency *int     `json:"PerExecutionEnvironmentMaxConcurrency,omitempty"`
}

// CreateFunctionResponse is the response for CreateFunction.
type CreateFunctionResponse struct {
	FunctionName     string       `json:"FunctionName"`
	FunctionArn      string       `json:"FunctionArn"`
	Runtime          string       `json:"Runtime,omitempty"`
	Role             string       `json:"Role"`
	Handler          string       `json:"Handler,omitempty"`
	CodeSize         int64        `json:"CodeSize"`
	Description      string       `json:"Description,omitempty"`
	Timeout          int          `json:"Timeout"`
	MemorySize       int          `json:"MemorySize"`
	LastModified     string       `json:"LastModified"`
	CodeSha256       string       `json:"CodeSha256"`
	Version          string       `json:"Version"`
	State            string       `json:"State,omitempty"`
	StateReason      string       `json:"StateReason,omitempty"`
	StateReasonCode  string       `json:"StateReasonCode,omitempty"`
	LastUpdateStatus string       `json:"LastUpdateStatus,omitempty"`
	PackageType      string       `json:"PackageType,omitempty"`
	Architectures    []string     `json:"Architectures,omitempty"`
	Environment      *Environment `json:"Environment,omitempty"`
	RevisionID       string       `json:"RevisionId,omitempty"`

	CapacityProviderConfig *CapacityProviderConfig `json:"CapacityProviderConfig,omitempty"`

	FunctionSettingsResponse
}

// GetFunctionResponse is the response for GetFunction.
type GetFunctionResponse struct {
	Configuration *FunctionConfiguration `json:"Configuration"`
	Code          *FunctionCodeLocation  `json:"Code,omitempty"`
	Tags          map[string]string      `json:"Tags,omitempty"`
}

// FunctionConfiguration contains function configuration details.
type FunctionConfiguration struct {
	FunctionName     string       `json:"FunctionName"`
	FunctionArn      string       `json:"FunctionArn"`
	Runtime          string       `json:"Runtime,omitempty"`
	Role             string       `json:"Role"`
	Handler          string       `json:"Handler,omitempty"`
	CodeSize         int64        `json:"CodeSize"`
	Description      string       `json:"Description,omitempty"`
	Timeout          int          `json:"Timeout"`
	MemorySize       int          `json:"MemorySize"`
	LastModified     string       `json:"LastModified"`
	CodeSha256       string       `json:"CodeSha256"`
	Version          string       `json:"Version"`
	State            string       `json:"State,omitempty"`
	StateReason      string       `json:"StateReason,omitempty"`
	StateReasonCode  string       `json:"StateReasonCode,omitempty"`
	LastUpdateStatus string       `json:"LastUpdateStatus,omitempty"`
	PackageType      string       `json:"PackageType,omitempty"`
	Architectures    []string     `json:"Architectures,omitempty"`
	Environment      *Environment `json:"Environment,omitempty"`
	RevisionID       string       `json:"RevisionId,omitempty"`

	CapacityProviderConfig *CapacityProviderConfig `json:"CapacityProviderConfig,omitempty"`

	FunctionSettingsResponse
}

// PublishVersionRequest is the request for PublishVersion.
type PublishVersionRequest struct {
	Description string `json:"Description,omitempty"`
	CodeSha256  string `json:"CodeSha256,omitempty"`
	RevisionID  string `json:"RevisionId,omitempty"`
	PublishTo   string `json:"PublishTo,omitempty"` // refused: kumo has no $LATEST.PUBLISHED
}

// FunctionCodeLocation contains the location of the function code.
type FunctionCodeLocation struct {
	RepositoryType string `json:"RepositoryType,omitempty"`
	// Location and SourceKMSKeyArn are those of a zip archive.
	Location        string `json:"Location,omitempty"`
	SourceKMSKeyArn string `json:"SourceKMSKeyArn,omitempty"`
	// ImageURI and ResolvedImageURI are those of a container image.
	ImageURI         string `json:"ImageUri,omitempty"`
	ResolvedImageURI string `json:"ResolvedImageUri,omitempty"`
}

// ListFunctionsResponse is the response for ListFunctions.
type ListFunctionsResponse struct {
	Functions  []*FunctionConfiguration `json:"Functions"`
	NextMarker string                   `json:"NextMarker,omitempty"`
}

// UpdateFunctionCodeRequest is the request for UpdateFunctionCode.
type UpdateFunctionCodeRequest struct {
	ZipFile         []byte   `json:"ZipFile,omitempty"`
	S3Bucket        string   `json:"S3Bucket,omitempty"`
	S3Key           string   `json:"S3Key,omitempty"`
	S3ObjectVersion string   `json:"S3ObjectVersion,omitempty"`
	ImageURI        string   `json:"ImageURI,omitempty"`
	SourceKMSKeyArn string   `json:"SourceKMSKeyArn,omitempty"`
	Publish         bool     `json:"Publish,omitempty"`
	PublishTo       string   `json:"PublishTo,omitempty"` // refused, as by PublishVersion
	Architectures   []string `json:"Architectures,omitempty"`
	RevisionID      string   `json:"RevisionId,omitempty"`
	// imageDigest is the FunctionCode.ImageDigest of ImageURI.
	imageDigest string
}

// UpdateFunctionConfigurationRequest is the request for UpdateFunctionConfiguration.
type UpdateFunctionConfigurationRequest struct {
	Description    *string      `json:"Description,omitempty"` // empty clears it
	Handler        string       `json:"Handler,omitempty"`
	MemorySize     *int         `json:"MemorySize,omitempty"`
	Role           string       `json:"Role,omitempty"`
	Runtime        string       `json:"Runtime,omitempty"`
	Timeout        *int         `json:"Timeout,omitempty"`
	Environment    *Environment `json:"Environment,omitempty"`
	InvokeEndpoint string       `json:"InvokeEndpoint,omitempty"` // kumo extension
	RevisionID     string       `json:"RevisionId,omitempty"`

	CapacityProviderConfig *CapacityProviderConfig `json:"CapacityProviderConfig,omitempty"`

	FunctionSettings
}

// FunctionError represents a Lambda error.
type FunctionError struct {
	Type    string `json:"Type"`
	Message string `json:"Message"`
}

// Error implements the error interface.
func (e *FunctionError) Error() string {
	return e.Message
}

// Error codes for Lambda.
const (
	ErrResourceNotFound      = "ResourceNotFoundException"
	ErrResourceConflict      = "ResourceConflictException"
	ErrInvalidParameterValue = "InvalidParameterValueException"
	ErrServiceException      = "ServiceException"
	ErrTooManyRequests       = "TooManyRequestsException"
	ErrPreconditionFailed    = "PreconditionFailedException"
	ErrInvalidRequestContent = "InvalidRequestContentException"
)

// MessageRateExceeded is the message of a TooManyRequestsException.
const MessageRateExceeded = "Rate Exceeded."

// EventSourceMapping represents a Lambda event source mapping.
type EventSourceMapping struct {
	UUID                           string  `json:"UUID"`
	FunctionArn                    string  `json:"FunctionArn"`
	EventSourceArn                 string  `json:"EventSourceArn,omitempty"`
	State                          string  `json:"State"`
	StateTransitionReason          string  `json:"StateTransitionReason,omitempty"`
	BatchSize                      int     `json:"BatchSize,omitempty"`
	MaximumBatchingWindowInSeconds int     `json:"MaximumBatchingWindowInSeconds,omitempty"`
	Enabled                        *bool   `json:"Enabled,omitempty"`
	LastModified                   float64 `json:"LastModified,omitempty"`
	LastProcessingResult           string  `json:"LastProcessingResult,omitempty"`
	EventSourceMappingArn          string  `json:"EventSourceMappingArn,omitempty"`
	// Tags are saved with the mapping and returned by ListTags only.
	Tags map[string]string `json:"Tags,omitempty"`

	EventSourceSettings
}

// CreateEventSourceMappingRequest is the request for CreateEventSourceMapping.
type CreateEventSourceMappingRequest struct {
	FunctionName                   string            `json:"FunctionName"`
	EventSourceArn                 string            `json:"EventSourceArn,omitempty"`
	BatchSize                      int               `json:"BatchSize,omitempty"`
	MaximumBatchingWindowInSeconds int               `json:"MaximumBatchingWindowInSeconds,omitempty"`
	Enabled                        *bool             `json:"Enabled,omitempty"`
	Tags                           map[string]string `json:"Tags,omitempty"`

	EventSourceSettings
}

// EventSourceSettings are the settings a mapping returns as it was given them.
type EventSourceSettings struct {
	// SelfManagedEventSource stands in for EventSourceArn.
	SelfManagedEventSource            *SelfManagedEventSource            `json:"SelfManagedEventSource,omitempty"`
	SelfManagedKafkaEventSourceConfig *SelfManagedKafkaEventSourceConfig `json:"SelfManagedKafkaEventSourceConfig,omitempty"`
	SourceAccessConfigurations        []SourceAccessConfiguration        `json:"SourceAccessConfigurations,omitempty"`
	Topics                            []string                           `json:"Topics,omitempty"`
	StartingPosition                  string                             `json:"StartingPosition,omitempty"`
	StartingPositionTimestamp         float64                            `json:"StartingPositionTimestamp,omitempty"`
	Queues                            []string                           `json:"Queues,omitempty"`

	AmazonManagedKafkaEventSourceConfig *AmazonManagedKafkaEventSourceConfig `json:"AmazonManagedKafkaEventSourceConfig,omitempty"`

	ProcessingSettings
}

// ProcessingSettings are the settings of a mapping that an update can change. A
// nil field keeps what the mapping has, and an empty one removes it.
// https://docs.aws.amazon.com/lambda/latest/api/API_UpdateEventSourceMapping.html
type ProcessingSettings struct {
	BisectBatchOnFunctionError  *bool                            `json:"BisectBatchOnFunctionError,omitempty"`
	DestinationConfig           *DestinationConfig               `json:"DestinationConfig,omitempty"`
	DocumentDBEventSourceConfig *DocumentDBEventSourceConfig     `json:"DocumentDBEventSourceConfig,omitempty"`
	FilterCriteria              *FilterCriteria                  `json:"FilterCriteria,omitempty"`
	FunctionResponseTypes       []string                         `json:"FunctionResponseTypes,omitempty"`
	KMSKeyArn                   *string                          `json:"KMSKeyArn,omitempty"`
	LoggingConfig               json.RawMessage                  `json:"LoggingConfig,omitempty"`
	MaximumRecordAgeInSeconds   *int                             `json:"MaximumRecordAgeInSeconds,omitempty"`
	MaximumRetryAttempts        *int                             `json:"MaximumRetryAttempts,omitempty"`
	MetricsConfig               *EventSourceMappingMetricsConfig `json:"MetricsConfig,omitempty"`
	ParallelizationFactor       *int                             `json:"ParallelizationFactor,omitempty"`
	ProvisionedPollerConfig     *ProvisionedPollerConfig         `json:"ProvisionedPollerConfig,omitempty"`
	ScalingConfig               *ScalingConfig                   `json:"ScalingConfig,omitempty"`
	TumblingWindowInSeconds     *int                             `json:"TumblingWindowInSeconds,omitempty"`
}

// DestinationConfig says where a mapping sends the records it gives up on, and
// where the results of asynchronous invocations go.
type DestinationConfig struct {
	OnFailure *Destination `json:"OnFailure,omitempty"`
	// OnSuccess is what mappings refuse.
	OnSuccess *Destination `json:"OnSuccess,omitempty"`
}

// Destination is the resource records are sent to.
type Destination struct {
	Destination string `json:"Destination,omitempty"`
}

// DocumentDBEventSourceConfig says what a mapping reads from a DocumentDB
// cluster.
type DocumentDBEventSourceConfig struct {
	CollectionName string `json:"CollectionName,omitempty"`
	DatabaseName   string `json:"DatabaseName,omitempty"`
	FullDocument   string `json:"FullDocument,omitempty"`
}

// FilterCriteria selects the records a mapping invokes the function with.
type FilterCriteria struct {
	Filters []Filter `json:"Filters,omitempty"`
}

// Filter is one event filtering pattern.
type Filter struct {
	Pattern string `json:"Pattern,omitempty"`
}

// EventSourceMappingMetricsConfig names the metrics a mapping produces.
type EventSourceMappingMetricsConfig struct {
	Metrics []string `json:"Metrics,omitempty"`
}

// ProvisionedPollerConfig bounds the event pollers of a mapping in provisioned
// mode.
type ProvisionedPollerConfig struct {
	MaximumPollers  *int   `json:"MaximumPollers,omitempty"`
	MinimumPollers  *int   `json:"MinimumPollers,omitempty"`
	PollerGroupName string `json:"PollerGroupName,omitempty"`
}

// ScalingConfig limits how many instances an SQS mapping invokes at once.
type ScalingConfig struct {
	MaximumConcurrency *int `json:"MaximumConcurrency,omitempty"`
}

// AmazonManagedKafkaEventSourceConfig holds how a mapping consumes an Amazon MSK
// cluster.
type AmazonManagedKafkaEventSourceConfig struct {
	ConsumerGroupID      string          `json:"ConsumerGroupId,omitempty"`
	SchemaRegistryConfig json.RawMessage `json:"SchemaRegistryConfig,omitempty"`
}

// SelfManagedEventSource is a self-managed Apache Kafka cluster.
type SelfManagedEventSource struct {
	Endpoints map[string][]string `json:"Endpoints,omitempty"`
}

// SelfManagedKafkaEventSourceConfig holds how a mapping consumes a
// self-managed Apache Kafka cluster.
type SelfManagedKafkaEventSourceConfig struct {
	ConsumerGroupID      string          `json:"ConsumerGroupId,omitempty"`
	ConsumptionMode      string          `json:"ConsumptionMode,omitempty"` // empty is Stream
	SchemaRegistryConfig json.RawMessage `json:"SchemaRegistryConfig,omitempty"`
}

// SourceAccessConfiguration is one authentication or network setting of an
// event source.
type SourceAccessConfiguration struct {
	Type string `json:"Type,omitempty"`
	URI  string `json:"URI,omitempty"`
}

// UpdateEventSourceMappingRequest is the request for UpdateEventSourceMapping.
type UpdateEventSourceMappingRequest struct {
	FunctionName                   string `json:"FunctionName,omitempty"`
	BatchSize                      int    `json:"BatchSize,omitempty"`
	MaximumBatchingWindowInSeconds *int   `json:"MaximumBatchingWindowInSeconds,omitempty"` // 0 removes it
	Enabled                        *bool  `json:"Enabled,omitempty"`

	SelfManagedKafkaEventSourceConfig *SelfManagedKafkaEventSourceConfig `json:"SelfManagedKafkaEventSourceConfig,omitempty"`
	SourceAccessConfigurations        []SourceAccessConfiguration        `json:"SourceAccessConfigurations,omitempty"` // nil keeps them

	AmazonManagedKafkaEventSourceConfig *AmazonManagedKafkaEventSourceConfig `json:"AmazonManagedKafkaEventSourceConfig,omitempty"`

	ProcessingSettings
}

// ListEventSourceMappingsResponse is the response for ListEventSourceMappings.
type ListEventSourceMappingsResponse struct {
	EventSourceMappings []*EventSourceMapping `json:"EventSourceMappings"`
	NextMarker          string                `json:"NextMarker,omitempty"`
}

// listVersionsByFunctionResponse is the wire shape of ListVersionsByFunction.
type listVersionsByFunctionResponse struct {
	Versions   []*FunctionConfiguration `json:"Versions"`
	NextMarker string                   `json:"NextMarker,omitempty"`
}

// listAliasesResponse is the wire shape of ListAliases.
type listAliasesResponse struct {
	Aliases    []*AliasConfiguration `json:"Aliases"`
	NextMarker string                `json:"NextMarker,omitempty"`
}

// AliasConfiguration is a Lambda alias: a name for a version, which may share
// its requests with a second one.
type AliasConfiguration struct {
	Name            string                     `json:"Name"`
	AliasArn        string                     `json:"AliasArn"`
	FunctionVersion string                     `json:"FunctionVersion"`
	Description     string                     `json:"Description,omitempty"`
	RevisionID      string                     `json:"RevisionId,omitempty"`
	RoutingConfig   *AliasRoutingConfiguration `json:"RoutingConfig,omitempty"`
}

// AliasRoutingConfiguration gives the share, from 0 to 1, of an alias's
// requests that a second version receives.
type AliasRoutingConfiguration struct {
	AdditionalVersionWeights map[string]float64 `json:"AdditionalVersionWeights,omitempty"`
}

// CreateAliasRequest is the request for CreateAlias.
type CreateAliasRequest struct {
	Name            string                     `json:"Name"`
	FunctionVersion string                     `json:"FunctionVersion"`
	Description     string                     `json:"Description,omitempty"`
	RoutingConfig   *AliasRoutingConfiguration `json:"RoutingConfig,omitempty"`
}

// UpdateAliasRequest is the request for UpdateAlias. Absent fields are left as
// they are.
type UpdateAliasRequest struct {
	FunctionVersion string                     `json:"FunctionVersion,omitempty"`
	Description     *string                    `json:"Description,omitempty"`
	RevisionID      string                     `json:"RevisionId,omitempty"`
	RoutingConfig   *AliasRoutingConfiguration `json:"RoutingConfig,omitempty"`
}

// getFunctionCodeSigningConfigResponse mirrors AWS's response.
type getFunctionCodeSigningConfigResponse struct {
	FunctionName         string `json:"FunctionName"`
	CodeSigningConfigArn string `json:"CodeSigningConfigArn,omitempty"`
}

// FunctionEventInvokeSettings bounds the retries of the asynchronous
// invocations of a function and names where their results go. It is the request
// body of PutFunctionEventInvokeConfig and UpdateFunctionEventInvokeConfig.
//
// kumo keeps DestinationConfig and sends nothing to it.
type FunctionEventInvokeSettings struct {
	MaximumRetryAttempts     *int               `json:"MaximumRetryAttempts,omitempty"`
	MaximumEventAgeInSeconds *int               `json:"MaximumEventAgeInSeconds,omitempty"`
	DestinationConfig        *DestinationConfig `json:"DestinationConfig,omitempty"`
}

// FunctionEventInvokeConfig is the stored settings of one version or alias of a
// function.
type FunctionEventInvokeConfig struct {
	FunctionArn  string    `json:"FunctionArn"`
	LastModified time.Time `json:"LastModified"`
	FunctionEventInvokeSettings
}

// functionEventInvokeConfigResponse is a config as the API reports it.
type functionEventInvokeConfigResponse struct {
	FunctionArn  string  `json:"FunctionArn"`
	LastModified float64 `json:"LastModified"`
	FunctionEventInvokeSettings
}

// listFunctionEventInvokeConfigsResponse mirrors AWS's response.
type listFunctionEventInvokeConfigsResponse struct {
	FunctionEventInvokeConfigs []functionEventInvokeConfigResponse `json:"FunctionEventInvokeConfigs"`
	NextMarker                 string                              `json:"NextMarker,omitempty"`
}

// addPermissionRequest is the request body for AddPermission.
type addPermissionRequest struct {
	Action              string `json:"Action"`
	FunctionName        string `json:"FunctionName,omitempty"`
	Principal           string `json:"Principal"`
	SourceArn           string `json:"SourceArn,omitempty"`
	SourceAccount       string `json:"SourceAccount,omitempty"`
	StatementID         string `json:"StatementId"`
	EventSourceToken    string `json:"EventSourceToken,omitempty"`
	RevisionID          string `json:"RevisionId,omitempty"`
	PrincipalOrgID      string `json:"PrincipalOrgID,omitempty"`
	FunctionURLAuthType string `json:"FunctionUrlAuthType,omitempty"`
	// InvokedViaFunctionURL is nil when the request does not say.
	InvokedViaFunctionURL *bool `json:"InvokedViaFunctionUrl,omitempty"`
}

// addPermissionResponse is the response for AddPermission.
type addPermissionResponse struct {
	Statement string `json:"Statement"`
}

// getPolicyResponse is the response for GetPolicy when a policy exists.
type getPolicyResponse struct {
	Policy     string `json:"Policy"`
	RevisionID string `json:"RevisionId"`
}

// listTagsResponse is the response for ListTags.
type listTagsResponse struct {
	Tags map[string]string `json:"Tags"`
}

// tagResourceRequest is the request body for TagResource.
type tagResourceRequest struct {
	Tags map[string]string `json:"Tags"`
}

// kinesisEvent is what a function is given for the records of a Kinesis stream.
// https://docs.aws.amazon.com/lambda/latest/dg/with-kinesis.html
type kinesisEvent struct {
	Records []kinesisEventRecord `json:"Records"`
}

type kinesisEventRecord struct {
	Kinesis           kinesisEventData `json:"kinesis"`
	EventSource       string           `json:"eventSource"`
	EventVersion      string           `json:"eventVersion"`
	EventID           string           `json:"eventID"`
	EventName         string           `json:"eventName"`
	InvokeIdentityArn string           `json:"invokeIdentityArn"`
	AWSRegion         string           `json:"awsRegion"`
	EventSourceARN    string           `json:"eventSourceARN"`
}

type kinesisEventData struct {
	KinesisSchemaVersion        string  `json:"kinesisSchemaVersion"`
	PartitionKey                string  `json:"partitionKey"`
	SequenceNumber              string  `json:"sequenceNumber"`
	Data                        []byte  `json:"data"`
	ApproximateArrivalTimestamp float64 `json:"approximateArrivalTimestamp"`
}

// failureRecord describes records that a mapping gave up on.
// https://docs.aws.amazon.com/lambda/latest/dg/kinesis-on-failure-destination.html
type failureRecord struct {
	RequestContext  failureRequest   `json:"requestContext"`
	ResponseContext *failureResponse `json:"responseContext,omitempty"`
	Version         string           `json:"version"`
	Timestamp       string           `json:"timestamp"`
	BatchInfo       failureBatch     `json:"KinesisBatchInfo"`
	// Payload is the event itself, which only an S3 destination is sent.
	Payload string `json:"payload,omitempty"`
}

type failureRequest struct {
	RequestID              string `json:"requestId"`
	FunctionArn            string `json:"functionArn"`
	Condition              string `json:"condition"`
	ApproximateInvokeCount int    `json:"approximateInvokeCount"`
}

type failureResponse struct {
	StatusCode      int    `json:"statusCode"`
	ExecutedVersion string `json:"executedVersion"`
	FunctionError   string `json:"functionError,omitempty"`
}

type failureBatch struct {
	ShardID                         string `json:"shardId"`
	StartSequenceNumber             string `json:"startSequenceNumber"`
	EndSequenceNumber               string `json:"endSequenceNumber"`
	ApproximateArrivalOfFirstRecord string `json:"approximateArrivalOfFirstRecord"`
	ApproximateArrivalOfLastRecord  string `json:"approximateArrivalOfLastRecord"`
	BatchSize                       int    `json:"batchSize"`
	StreamArn                       string `json:"streamArn"`
}
