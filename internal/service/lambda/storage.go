package lambda

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws/arn"
	"github.com/google/uuid"

	"github.com/sivchari/kumo/internal/service"
	"github.com/sivchari/kumo/internal/storage"
)

// Default values.
const defaultRegion = "us-east-1"

// latestVersion names the unpublished version, the one updates change.
const latestVersion = "$LATEST"

// Storage defines the Lambda storage interface.
type Storage interface {
	CreateFunction(ctx context.Context, req *CreateFunctionRequest) (*Function, error)
	GetFunction(ctx context.Context, name string) (*Function, error)
	DeleteFunction(ctx context.Context, name string) error
	ListFunctions(ctx context.Context, marker string, maxItems int) ([]*Function, string, error)
	ListFunctionVersions(ctx context.Context, marker string, maxItems int) ([]*Function, string, error)
	UpdateFunctionCode(ctx context.Context, name string, req *UpdateFunctionCodeRequest) (*Function, error)
	UpdateFunctionConfiguration(ctx context.Context, name string, req *UpdateFunctionConfigurationRequest) (*Function, error)

	// Tag operations
	ListTags(ctx context.Context, arn string) (map[string]string, error)
	TagResource(ctx context.Context, arn string, tags map[string]string) error
	UntagResource(ctx context.Context, arn string, tagKeys []string) error

	// Function URL operations
	CreateFunctionURLConfig(ctx context.Context, functionName string, spec FunctionURLConfigSpec) (*FunctionURLConfig, error)
	GetFunctionURLConfig(ctx context.Context, functionName string) (*FunctionURLConfig, error)
	UpdateFunctionURLConfig(ctx context.Context, functionName string, update FunctionURLConfigUpdate) (*FunctionURLConfig, error)
	DeleteFunctionURLConfig(ctx context.Context, functionName string) error
	ListFunctionURLConfigs(ctx context.Context, functionName string) ([]*FunctionURLConfig, error)
	LookupFunctionURL(ctx context.Context, urlID string) (*FunctionURLConfig, string, error)

	// Permission operations
	AddPermission(ctx context.Context, functionName string, stmt *PolicyStatement, revisionID string) error
	RemovePermission(ctx context.Context, functionName, statementID, revisionID string) error
	GetPolicy(ctx context.Context, functionName string) (*ResourcePolicy, error)

	// Version operations
	ResolveFunction(ctx context.Context, functionName string, draw float64) (*Function, error)
	PublishVersion(ctx context.Context, functionName string, req *PublishVersionRequest) (*Function, error)
	ListVersionsByFunction(ctx context.Context, functionName string) ([]*Function, error)
	DeleteVersion(ctx context.Context, functionName, version string) error

	// Alias operations
	CreateAlias(ctx context.Context, functionName string, req *CreateAliasRequest) (*AliasConfiguration, error)
	GetAlias(ctx context.Context, functionName, name string) (*AliasConfiguration, error)
	UpdateAlias(ctx context.Context, functionName, name string, req *UpdateAliasRequest) (*AliasConfiguration, error)
	DeleteAlias(ctx context.Context, functionName, name string) error
	ListAliases(ctx context.Context, functionName, functionVersion string) ([]*AliasConfiguration, error)

	// Read-only accessors
	PutFunctionEventInvokeConfig(ctx context.Context, functionName string, settings *FunctionEventInvokeSettings) (*FunctionEventInvokeConfig, error)
	UpdateFunctionEventInvokeConfig(ctx context.Context, functionName string, settings *FunctionEventInvokeSettings) (*FunctionEventInvokeConfig, error)
	GetFunctionEventInvokeConfig(ctx context.Context, functionName string) (*FunctionEventInvokeConfig, error)
	DeleteFunctionEventInvokeConfig(ctx context.Context, functionName string) error
	ListFunctionEventInvokeConfigs(ctx context.Context, functionName string) ([]*FunctionEventInvokeConfig, error)
	GetFunctionCodeSigningConfig(ctx context.Context, functionName string) (string, error)

	// EventSourceMapping operations
	CreateEventSourceMapping(ctx context.Context, req *CreateEventSourceMappingRequest) (*EventSourceMapping, error)
	GetEventSourceMapping(ctx context.Context, uuid string) (*EventSourceMapping, error)
	DeleteEventSourceMapping(ctx context.Context, uuid string) error
	ListEventSourceMappings(ctx context.Context, functionName, eventSourceArn, marker string, maxItems int) ([]*EventSourceMapping, string, error)
	UpdateEventSourceMapping(ctx context.Context, uuid string, req *UpdateEventSourceMappingRequest) (*EventSourceMapping, error)
}

// Option is a configuration option for MemoryStorage.
type Option func(*MemoryStorage)

// WithDataDir enables persistent storage in the specified directory.
func WithDataDir(dir string) Option {
	return func(s *MemoryStorage) {
		s.dataDir = dir
	}
}

// Compile-time interface checks.
var (
	_ json.Marshaler   = (*MemoryStorage)(nil)
	_ json.Unmarshaler = (*MemoryStorage)(nil)
)

// MemoryStorage implements Storage with in-memory data.
type MemoryStorage struct {
	mu                  sync.RWMutex                   `json:"-"`
	Functions           map[string]*Function           `json:"functions"`
	EventSourceMappings map[string]*EventSourceMapping `json:"eventSourceMappings"`
	FunctionURLs        map[string]*FunctionURLConfig  `json:"functionUrls,omitempty"` // keyed by function name
	Releases            map[string]*releases           `json:"releases,omitempty"`     // keyed by function name
	// EventInvokeConfigs is keyed by function name and qualifier.
	EventInvokeConfigs map[string]*FunctionEventInvokeConfig `json:"eventInvokeConfigs,omitempty"`
	// StreamCheckpoints is keyed by the UUID of an event source mapping.
	StreamCheckpoints map[string]*streamCheckpoint `json:"streamCheckpoints,omitempty"`
	baseURL           string
	region            string
	accountID         string
	dataDir           string
}

// NewMemoryStorage creates a new in-memory storage.
func NewMemoryStorage(baseURL string, opts ...Option) *MemoryStorage {
	region := os.Getenv("AWS_DEFAULT_REGION")
	if region == "" {
		region = defaultRegion
	}

	s := &MemoryStorage{
		Functions:           make(map[string]*Function),
		EventSourceMappings: make(map[string]*EventSourceMapping),
		FunctionURLs:        make(map[string]*FunctionURLConfig),
		Releases:            make(map[string]*releases),
		EventInvokeConfigs:  make(map[string]*FunctionEventInvokeConfig),
		StreamCheckpoints:   make(map[string]*streamCheckpoint),
		baseURL:             baseURL,
		region:              region,
		accountID:           service.AccountID(),
	}
	for _, o := range opts {
		o(s)
	}

	if s.dataDir != "" {
		_ = storage.Load(s.dataDir, "lambda", s)
	}

	return s
}

// MarshalJSON serializes the storage state to JSON.
func (s *MemoryStorage) MarshalJSON() ([]byte, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	type Alias MemoryStorage

	data, err := json.Marshal(&struct{ *Alias }{Alias: (*Alias)(s)})
	if err != nil {
		return nil, fmt.Errorf("failed to marshal: %w", err)
	}

	return data, nil
}

// UnmarshalJSON restores the storage state from JSON.
func (s *MemoryStorage) UnmarshalJSON(data []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	type Alias MemoryStorage

	aux := &struct{ *Alias }{Alias: (*Alias)(s)}

	if err := json.Unmarshal(data, aux); err != nil {
		return fmt.Errorf("failed to unmarshal: %w", err)
	}

	if s.Functions == nil {
		s.Functions = make(map[string]*Function)
	}

	// Snapshots written before LastUpdateStatus or RevisionID existed restore
	// them empty; updates were applied synchronously then too.
	for _, fn := range s.Functions {
		if fn.LastUpdateStatus == "" {
			fn.LastUpdateStatus = "Successful"
		}

		if fn.RevisionID == "" {
			fn.RevisionID = uuid.NewString()
		}
	}

	// Snapshots without versions have no releases.
	if s.Releases == nil {
		s.Releases = make(map[string]*releases)
	}

	if s.EventSourceMappings == nil {
		s.EventSourceMappings = make(map[string]*EventSourceMapping)
	}

	// Snapshots written before mappings had an ARN restore them without one.
	for id, m := range s.EventSourceMappings {
		m.EventSourceMappingArn = cmp.Or(m.EventSourceMappingArn, mappingARN(m.FunctionArn, id))
	}

	if s.FunctionURLs == nil {
		s.FunctionURLs = make(map[string]*FunctionURLConfig)
	}

	if s.EventInvokeConfigs == nil {
		s.EventInvokeConfigs = make(map[string]*FunctionEventInvokeConfig)
	}

	if s.StreamCheckpoints == nil {
		s.StreamCheckpoints = make(map[string]*streamCheckpoint)
	}

	return nil
}

// saveLocked persists the current state to disk while the caller holds the lock.
func (s *MemoryStorage) saveLocked() {
	if s.dataDir == "" {
		return
	}

	storage.ScheduleSave(s.dataDir, "lambda", s.MarshalJSON)
}

// Close saves the storage state to disk if persistence is enabled.
func (s *MemoryStorage) Close() error {
	if s.dataDir == "" {
		return nil
	}

	if err := storage.Save(s.dataDir, "lambda", s); err != nil {
		return fmt.Errorf("failed to save: %w", err)
	}

	return nil
}

// CreateFunction creates a new Lambda function.
func (s *MemoryStorage) CreateFunction(_ context.Context, req *CreateFunctionRequest) (*Function, error) {
	name, err := newFunctionName(req.FunctionName)
	if err != nil {
		return nil, err
	}

	named := *req
	named.FunctionName = name
	req = &named

	if err := checkDescription(req.Description); err != nil {
		return nil, err
	}

	if err := checkPublishTo(req.PublishTo); err != nil {
		return nil, err
	}

	if err := req.checkPackage(); err != nil {
		return nil, err
	}

	if err := checkCapacityProvider(req.CapacityProviderConfig); err != nil {
		return nil, err
	}

	if err := checkLimits(req.MemorySize, req.Timeout, req.CapacityProviderConfig != nil); err != nil {
		return nil, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if _, exists := s.Functions[req.FunctionName]; exists {
		return nil, &FunctionError{
			Type:    ErrResourceConflict,
			Message: fmt.Sprintf("Function already exist: %s", req.FunctionName),
		}
	}

	fn := s.buildFunction(req)
	s.Functions[req.FunctionName] = fn

	if req.Publish {
		fn = s.publishLocked(fn, "")
	}

	s.saveLocked()

	return fn.clone(), nil
}

// clone returns a copy that later writes to f do not reach. Storage methods
// return copies because their callers read them without the lock. Values that
// are only ever replaced as a whole, such as Environment, stay shared.
func (f *Function) clone() *Function {
	out := *f
	out.Tags = maps.Clone(f.Tags)
	out.Policy = f.Policy.clone()

	if f.Code != nil {
		code := *f.Code
		out.Code = &code
	}

	return &out
}

func (p *ResourcePolicy) clone() *ResourcePolicy {
	if p == nil {
		return nil
	}

	out := *p
	out.Statements = slices.Clone(p.Statements)

	return &out
}

// clone returns a copy of m as the API returns it, without its tags.
func (m *EventSourceMapping) clone() *EventSourceMapping {
	out := *m
	out.Tags = nil

	return &out
}

// The memory in MB and the timeout in seconds of a function. The managed
// maximums are those of Lambda Managed Instances.
// https://docs.aws.amazon.com/lambda/latest/dg/gettingstarted-limits.html
// https://docs.aws.amazon.com/lambda/latest/api/API_CreateFunction.html
const (
	minMemorySize        = 128 // also the default
	maxMemorySize        = 10240
	maxManagedMemorySize = 32768
	minTimeout           = 1
	maxTimeout           = 1800
	maxManagedTimeout    = 5400
	defaultTimeout       = 3
)

// checkLimits refuses a memory size or timeout outside the quotas, which are
// higher for a function of Managed Instances. A nil setting is not set.
func checkLimits(memorySize, timeout *int, managed bool) error {
	highestMemorySize, highestTimeout := maxMemorySize, maxTimeout
	if managed {
		highestMemorySize, highestTimeout = maxManagedMemorySize, maxManagedTimeout
	}

	if err := checkRange("MemorySize", memorySize, minMemorySize, highestMemorySize); err != nil {
		return err
	}

	return checkRange("Timeout", timeout, minTimeout, highestTimeout)
}

func checkRange(field string, value *int, lowest, highest int) error {
	if value == nil || (*value >= lowest && *value <= highest) {
		return nil
	}

	bound := fmt.Sprintf("greater than or equal to %d", lowest)
	if *value > highest {
		bound = fmt.Sprintf("less than or equal to %d", highest)
	}

	return &FunctionError{
		Type: ErrInvalidParameterValue,
		Message: fmt.Sprintf("1 validation error detected: '%s' value failed to satisfy constraint: "+
			"Member must have value %s", field, bound),
	}
}

// buildFunction creates a Function from a CreateFunctionRequest with defaults applied.
func (s *MemoryStorage) buildFunction(req *CreateFunctionRequest) *Function {
	// The CodeSha256 of an image is its digest, in hexadecimal.
	codeHash := sha256.Sum256(req.Code.ZipFile)
	codeSha256 := base64.StdEncoding.EncodeToString(codeHash[:])

	if req.packageTypeOf() == packageTypeImage {
		_, codeSha256 = resolveImage(req.Code.ImageURI)
		codeSha256 = cmp.Or(req.Code.ImageDigest, codeSha256)
	}

	timeout := defaultTimeout
	if req.Timeout != nil {
		timeout = *req.Timeout
	}

	memorySize := minMemorySize
	if req.MemorySize != nil {
		memorySize = *req.MemorySize
	}

	architectures := req.Architectures
	if len(architectures) == 0 {
		architectures = []string{"x86_64"}
	}

	return &Function{
		FunctionName: req.FunctionName,
		FunctionArn:  fmt.Sprintf("arn:aws:lambda:%s:%s:function:%s", s.region, s.accountID, req.FunctionName),
		Runtime:      req.Runtime,
		Role:         req.Role,
		Handler:      req.Handler,
		Description:  req.Description,
		Timeout:      timeout,
		MemorySize:   memorySize,
		CodeSize:     int64(len(req.Code.ZipFile)),
		CodeSha256:   codeSha256,
		Version:      latestVersion,
		RevisionID:   uuid.NewString(),
		LastModified: time.Now().UTC(),
		State:        "Active",
		// kumo applies configuration/code updates synchronously, so the
		// last update is always complete; AWS first sets Successful when
		// creation finishes. The terraform AWS provider polls this until
		// it reaches Successful after every update.
		LastUpdateStatus: "Successful",
		PackageType:      req.packageTypeOf(),
		Architectures:    architectures,
		Environment:      req.Environment,
		Tags:             req.Tags,
		InvokeEndpoint:   req.InvokeEndpoint,

		CapacityProviderConfig: req.CapacityProviderConfig,
		FunctionSettings:       req.FunctionSettings,
		Code: &FunctionCode{
			ZipFile:         req.Code.ZipFile,
			S3Bucket:        req.Code.S3Bucket,
			S3Key:           req.Code.S3Key,
			S3ObjectVersion: req.Code.S3ObjectVersion,
			ImageURI:        req.Code.ImageURI,
			ImageDigest:     req.Code.ImageDigest,
			SourceKMSKeyArn: req.Code.SourceKMSKeyArn,
		},
	}
}

// functionNamePattern is the FunctionName pattern from the Lambda API
// reference: a function name, full ARN or partial ARN, each optionally
// followed by a version or alias qualifier.
// https://docs.aws.amazon.com/lambda/latest/api/API_GetFunction.html#API_GetFunction_RequestParameters
var functionNamePattern = regexp.MustCompile(
	`^(?:arn:(?:aws[a-zA-Z-]*)?:lambda:)?` +
		`(?:(?P<region>[a-z]{2}(?:(?:-gov)|(?:-iso(?:[a-z]?)))?-[a-z]+-\d{1}):)?` +
		`(?:(?P<account>\d{12}):)?` +
		`(?:function:)?` +
		`(?P<name>[a-zA-Z0-9-_\.]+)` +
		`(?::(?P<qualifier>\$LATEST(?:\.PUBLISHED)?|[a-zA-Z0-9-_]+))?$`)

// The longest FunctionName of CreateFunction, and the longest one given as a
// name alone.
// https://docs.aws.amazon.com/lambda/latest/api/API_CreateFunction.html#API_CreateFunction_RequestParameters
const (
	maxFunctionNameLength = 140
	maxBareNameLength     = 64
)

// newFunctionName returns the name of the function CreateFunction is to make:
// FunctionName itself, or the name in an ARN or partial ARN, whose region and
// account are not compared.
//
// It refuses a FunctionName that names a version or alias, since a new function
// has neither.
func newFunctionName(functionName string) (string, error) {
	refuse := func(constraint string) (string, error) {
		return "", &FunctionError{
			Type: ErrInvalidParameterValue,
			Message: fmt.Sprintf("1 validation error detected: Value '%s' at 'functionName' failed to satisfy "+
				"constraint: %s", functionName, constraint),
		}
	}

	m := functionNamePattern.FindStringSubmatch(functionName)

	switch {
	case m == nil:
		return refuse("Member must satisfy regular expression pattern: " + functionNamePattern.String())
	case len(functionName) > maxFunctionNameLength:
		return refuse(fmt.Sprintf("Member must have length less than or equal to %d", maxFunctionNameLength))
	}

	name := m[functionNamePattern.SubexpIndex("name")]

	switch qualifier := m[functionNamePattern.SubexpIndex("qualifier")]; {
	case qualifier != "" && qualifier != latestVersion:
		return refuse("Member must not name a version or alias")
	case len(name) > maxBareNameLength && strings.TrimSuffix(functionName, ":"+qualifier) == name:
		return refuse(fmt.Sprintf("Member must have length less than or equal to %d", maxBareNameLength))
	}

	return name, nil
}

// lookupLocked finds the function a FunctionName refers to, for the
// operations that only take $LATEST: a name qualified with a version or alias
// finds nothing. The caller must hold s.mu.
func (s *MemoryStorage) lookupLocked(functionName string) (*Function, bool) {
	fn, qualifier, ok := s.addressLocked(functionName)

	return fn, ok && (qualifier == "" || qualifier == latestVersion)
}

// addressLocked splits a FunctionName into the function and the qualifier,
// without checking that the qualifier names anything. As in the Lambda API,
// it accepts the function name, the full ARN or a partial ARN. A region or
// account that does not match this storage finds nothing. An exact key match
// wins, so a function whose name itself looks like an ARN stays reachable by
// that name. The caller must hold s.mu.
func (s *MemoryStorage) addressLocked(functionName string) (*Function, string, bool) {
	if fn, ok := s.Functions[functionName]; ok {
		return fn, "", true
	}

	m := functionNamePattern.FindStringSubmatch(functionName)
	if m == nil {
		return nil, "", false
	}

	region := m[functionNamePattern.SubexpIndex("region")]
	account := m[functionNamePattern.SubexpIndex("account")]

	if (region != "" && region != s.region) || (account != "" && account != s.accountID) {
		return nil, "", false
	}

	fn, ok := s.Functions[m[functionNamePattern.SubexpIndex("name")]]

	return fn, m[functionNamePattern.SubexpIndex("qualifier")], ok
}

// GetFunction retrieves the configuration a FunctionName addresses; a weighted
// alias gives its own version.
func (s *MemoryStorage) GetFunction(ctx context.Context, name string) (*Function, error) {
	return s.ResolveFunction(ctx, name, primaryOnly)
}

// DeleteFunction deletes a Lambda function.
func (s *MemoryStorage) DeleteFunction(_ context.Context, name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	fn, exists := s.lookupLocked(name)
	if !exists {
		return &FunctionError{
			Type:    ErrResourceNotFound,
			Message: fmt.Sprintf("Function not found: %s", name),
		}
	}

	delete(s.Functions, fn.FunctionName)
	maps.DeleteFunc(s.FunctionURLs, func(key string, _ *FunctionURLConfig) bool {
		return key == fn.FunctionName || strings.HasPrefix(key, fn.FunctionName+":")
	})
	maps.DeleteFunc(s.EventInvokeConfigs, func(key string, _ *FunctionEventInvokeConfig) bool {
		return strings.HasPrefix(key, fn.FunctionName+":")
	})
	s.retireReleasesLocked(fn.FunctionName)

	s.saveLocked()

	return nil
}

// ListFunctions lists one page of the functions in name order.
func (s *MemoryStorage) ListFunctions(_ context.Context, marker string, maxItems int) ([]*Function, string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	functions := make([]*Function, 0, len(s.Functions))
	for _, fn := range s.Functions {
		functions = append(functions, fn)
	}

	page, nextMarker := pageAfter(functions, func(fn *Function) string { return fn.FunctionName },
		marker, maxItems, maxFunctionsPerPage)

	for i, fn := range page {
		page[i] = fn.clone()
	}

	return page, nextMarker, nil
}

// ListFunctionVersions is ListFunctions with the published versions of each
// function after its $LATEST. The ARN of every entry is qualified.
func (s *MemoryStorage) ListFunctionVersions(_ context.Context, marker string, maxItems int) ([]*Function, string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	var versions []*Function

	for name, fn := range s.Functions {
		versions = append(versions, fn)

		if rel, ok := s.Releases[name]; ok {
			versions = slices.AppendSeq(versions, maps.Values(rel.Versions))
		}
	}

	// '!' sorts before every character of a function name, so the versions of
	// a function stay together and the functions keep their order.
	page, nextMarker := pageAfter(versions, func(fn *Function) string { return fn.FunctionName + "!" + versionOrder(fn) },
		marker, maxItems, maxFunctionsPerPage)

	for i, fn := range page {
		page[i] = fn.clone()

		if fn.Version == latestVersion {
			page[i].FunctionArn += ":" + latestVersion
		}
	}

	return page, nextMarker, nil
}

// UpdateFunctionCode updates the code of a Lambda function.
func (s *MemoryStorage) UpdateFunctionCode(_ context.Context, name string, req *UpdateFunctionCodeRequest) (*Function, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	fn, exists := s.lookupLocked(name)
	if !exists {
		return nil, &FunctionError{
			Type:    ErrResourceNotFound,
			Message: fmt.Sprintf("Function not found: %s", name),
		}
	}

	if err := checkPublishTo(req.PublishTo); err != nil {
		return nil, err
	}

	if err := checkRevision(fn.RevisionID, req.RevisionID, readFunction); err != nil {
		return nil, err
	}

	code := &FunctionCode{
		ZipFile: req.ZipFile, S3Bucket: req.S3Bucket, S3Key: req.S3Key,
		S3ObjectVersion: req.S3ObjectVersion, ImageURI: req.ImageURI,
	}
	if err := checkCodeOfPackage(fn.PackageType, code); err != nil {
		return nil, err
	}

	fn.applyCode(req)
	fn.RevisionID = uuid.NewString()
	fn.LastModified = time.Now().UTC()

	if req.Publish {
		fn = s.publishLocked(fn, "")
	}

	s.saveLocked()

	return fn.clone(), nil
}

// applyCode replaces the code of f with the parts present in req.
func (f *Function) applyCode(req *UpdateFunctionCodeRequest) {
	if f.Code == nil {
		f.Code = &FunctionCode{}
	}

	if len(req.ZipFile) > 0 {
		f.Code.ZipFile = req.ZipFile
		codeHash := sha256.Sum256(req.ZipFile)
		f.CodeSha256 = base64.StdEncoding.EncodeToString(codeHash[:])
		f.CodeSize = int64(len(req.ZipFile))
	}

	f.Code.S3Bucket = cmp.Or(req.S3Bucket, f.Code.S3Bucket)
	f.Code.S3Key = cmp.Or(req.S3Key, f.Code.S3Key)
	f.Code.S3ObjectVersion = cmp.Or(req.S3ObjectVersion, f.Code.S3ObjectVersion)
	f.Code.ImageURI = cmp.Or(req.ImageURI, f.Code.ImageURI)

	// A new archive has the key it is uploaded with, or none.
	if len(req.ZipFile) > 0 || req.S3Key != "" {
		f.Code.SourceKMSKeyArn = req.SourceKMSKeyArn
	}

	if f.PackageType == packageTypeImage && req.ImageURI != "" {
		_, f.CodeSha256 = resolveImage(req.ImageURI)
		f.CodeSha256 = cmp.Or(req.imageDigest, f.CodeSha256)
		f.Code.ImageDigest = req.imageDigest
	}

	// kumo does not fetch these, so it cannot tell unchanged content apart:
	// each such update counts as new code.
	if req.S3Bucket != "" || req.S3Key != "" || req.S3ObjectVersion != "" || req.ImageURI != "" {
		f.CodeGeneration++
	}

	if len(req.Architectures) > 0 {
		f.Architectures = req.Architectures
	}
}

// UpdateFunctionConfiguration updates the configuration of a Lambda function.
func (s *MemoryStorage) UpdateFunctionConfiguration(_ context.Context, name string, req *UpdateFunctionConfigurationRequest) (*Function, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	fn, exists := s.lookupLocked(name)
	if !exists {
		return nil, &FunctionError{
			Type:    ErrResourceNotFound,
			Message: fmt.Sprintf("Function not found: %s", name),
		}
	}

	if err := checkRevision(fn.RevisionID, req.RevisionID, readFunction); err != nil {
		return nil, err
	}

	if req.Description != nil {
		if err := checkDescription(*req.Description); err != nil {
			return nil, err
		}
	}

	if err := checkCapacityProvider(req.CapacityProviderConfig); err != nil {
		return nil, err
	}

	if err := checkSettingsOfPackage(fn.PackageType, req.Runtime, req.Handler); err != nil {
		return nil, err
	}

	config := cmp.Or(req.CapacityProviderConfig, fn.CapacityProviderConfig)
	if err := checkLimits(req.MemorySize, req.Timeout, config != nil); err != nil {
		return nil, err
	}

	fn.CapacityProviderConfig = config
	fn.applyConfiguration(req)
	fn.RevisionID = uuid.NewString()
	fn.LastModified = time.Now().UTC()

	s.saveLocked()

	return fn.clone(), nil
}

// applyConfiguration replaces the settings of f that are present in req.
func (f *Function) applyConfiguration(req *UpdateFunctionConfigurationRequest) {
	if req.Description != nil {
		f.Description = *req.Description
	}

	f.Handler = cmp.Or(req.Handler, f.Handler)
	f.Role = cmp.Or(req.Role, f.Role)
	f.Runtime = cmp.Or(req.Runtime, f.Runtime)
	f.InvokeEndpoint = cmp.Or(req.InvokeEndpoint, f.InvokeEndpoint)
	f.Environment = cmp.Or(req.Environment, f.Environment)
	f.update(&req.FunctionSettings)

	if req.MemorySize != nil {
		f.MemorySize = *req.MemorySize
	}

	if req.Timeout != nil {
		f.Timeout = *req.Timeout
	}
}

// policyLocked returns where the policy and the revision of what a
// FunctionName addresses are kept: the function, each version and each alias
// have their own. The caller must hold s.mu.
func (s *MemoryStorage) policyLocked(functionName string) (**ResourcePolicy, *string, error) {
	fn, qualifier, ok := s.addressLocked(functionName)
	if ok && qualifier != "" {
		if alias := s.aliasLocked(fn.FunctionName, qualifier); alias != nil {
			return &alias.Policy, &alias.RevisionID, nil
		}

		fn, ok = s.versionLocked(fn, qualifier)
	}

	if !ok {
		return nil, nil, s.notFoundLocked(functionName)
	}

	return &fn.Policy, &fn.RevisionID, nil
}

// AddPermission adds a statement to the resource policy of a function, version
// or alias. A non-empty revisionID must be the current one.
func (s *MemoryStorage) AddPermission(_ context.Context, functionName string, stmt *PolicyStatement, revisionID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	policy, revision, err := s.policyLocked(functionName)
	if err != nil {
		return err
	}

	if err := checkRevision(*revision, revisionID, readPolicy); err != nil {
		return err
	}

	if *policy == nil {
		*policy = &ResourcePolicy{
			Version: "2012-10-17",
			ID:      policyID(functionName),
		}
	}

	for _, existing := range (*policy).Statements {
		if existing.Sid == stmt.Sid {
			return &FunctionError{
				Type:    ErrResourceConflict,
				Message: fmt.Sprintf("The statement id (%s) provided already exists. Please provide a new statement id, or remove the existing statement.", stmt.Sid),
			}
		}
	}

	(*policy).Statements = append((*policy).Statements, stmt)
	*revision = uuid.NewString()

	s.saveLocked()

	return nil
}

// RemovePermission removes a statement from the resource policy of a function,
// version or alias. A non-empty revisionID must be the current one.
func (s *MemoryStorage) RemovePermission(_ context.Context, functionName, statementID, revisionID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	policy, revision, err := s.policyLocked(functionName)
	if err != nil {
		return err
	}

	if err := checkRevision(*revision, revisionID, readPolicy); err != nil {
		return err
	}

	if *policy == nil {
		return &FunctionError{
			Type:    ErrResourceNotFound,
			Message: "No policy is associated with the given resource.",
		}
	}

	for i, stmt := range (*policy).Statements {
		if stmt.Sid == statementID {
			(*policy).Statements = append((*policy).Statements[:i], (*policy).Statements[i+1:]...)
			*revision = uuid.NewString()

			s.saveLocked()

			return nil
		}
	}

	return &FunctionError{
		Type:    ErrResourceNotFound,
		Message: fmt.Sprintf("Statement %s is not found in resource policy.", statementID),
	}
}

// GetPolicy returns the resource policy of a function, version or alias.
func (s *MemoryStorage) GetPolicy(_ context.Context, functionName string) (*ResourcePolicy, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	policy, revision, err := s.policyLocked(functionName)
	if err != nil {
		return nil, err
	}

	out := (*policy).clone()
	if out != nil {
		out.RevisionID = *revision
	}

	return out, nil
}

// ListTags returns the tags of the function or event source mapping arn names.
func (s *MemoryStorage) ListTags(_ context.Context, arn string) (map[string]string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	tags, _, err := s.tagsLocked(arn)
	if err != nil {
		return nil, err
	}

	// A copy: callers serialize the result after the lock is released.
	out := make(map[string]string, len(tags))
	maps.Copy(out, tags)

	return out, nil
}

// TagResource adds or overwrites tags of the function or event source mapping
// arn names.
func (s *MemoryStorage) TagResource(_ context.Context, arn string, tags map[string]string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	current, replace, err := s.tagsLocked(arn)
	if err != nil {
		return err
	}

	if current == nil {
		current = make(map[string]string, len(tags))
		replace(current)
	}

	maps.Copy(current, tags)
	s.saveLocked()

	return nil
}

// UntagResource removes tags of the function or event source mapping arn names.
func (s *MemoryStorage) UntagResource(_ context.Context, arn string, tagKeys []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	tags, _, err := s.tagsLocked(arn)
	if err != nil {
		return err
	}

	for _, key := range tagKeys {
		delete(tags, key)
	}

	s.saveLocked()

	return nil
}

// tagsLocked returns the tags of the resource arn names, which may be nil, and
// a function that gives the resource another map. The caller must hold s.mu,
// for writing to change either.
func (s *MemoryStorage) tagsLocked(arn string) (map[string]string, func(map[string]string), error) {
	for _, fn := range s.Functions {
		if fn.FunctionArn == arn {
			return fn.Tags, func(tags map[string]string) { fn.Tags = tags }, nil
		}
	}

	for _, m := range s.EventSourceMappings {
		if m.EventSourceMappingArn == arn {
			return m.Tags, func(tags map[string]string) { m.Tags = tags }, nil
		}
	}

	return nil, nil, &FunctionError{
		Type:    ErrResourceNotFound,
		Message: fmt.Sprintf("Resource not found: %s", arn),
	}
}

// GetFunctionCodeSigningConfig returns the code signing config ARN for a function.
func (s *MemoryStorage) GetFunctionCodeSigningConfig(_ context.Context, functionName string) (string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if _, exists := s.lookupLocked(functionName); !exists {
		return "", &FunctionError{
			Type:    ErrResourceNotFound,
			Message: fmt.Sprintf("Function not found: %s", functionName),
		}
	}

	// Code signing is not modeled; return the function name only.
	return functionName, nil
}

// CreateEventSourceMapping creates a new event source mapping.
func (s *MemoryStorage) CreateEventSourceMapping(_ context.Context, req *CreateEventSourceMappingRequest) (*EventSourceMapping, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	fn, exists := s.mappingTargetLocked(req.FunctionName)
	if !exists {
		return nil, s.notFoundLocked(req.FunctionName)
	}

	if err := s.mappingConflictLocked(fn, req.EventSourceArn, ""); err != nil {
		return nil, err
	}

	if err := s.consumerGroupConflictLocked(req.consumerGroup()); err != nil {
		return nil, err
	}

	mapping, err := newEventSourceMapping(fn.FunctionArn, req)
	if err != nil {
		return nil, err
	}

	s.EventSourceMappings[mapping.UUID] = mapping

	// A mapping that starts at LATEST reads what arrives from now on.
	if mapping.readsKinesis() {
		s.StreamCheckpoints[mapping.UUID] = &streamCheckpoint{Since: time.Now()}
	}

	s.saveLocked()

	return mapping.clone(), nil
}

// GetEventSourceMapping retrieves an event source mapping by UUID.
func (s *MemoryStorage) GetEventSourceMapping(_ context.Context, uuid string) (*EventSourceMapping, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	mapping, exists := s.EventSourceMappings[uuid]
	if !exists {
		return nil, &FunctionError{
			Type:    ErrResourceNotFound,
			Message: fmt.Sprintf("Event source mapping not found: %s", uuid),
		}
	}

	return mapping.clone(), nil
}

// DeleteEventSourceMapping deletes an event source mapping.
func (s *MemoryStorage) DeleteEventSourceMapping(_ context.Context, uuid string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, exists := s.EventSourceMappings[uuid]; !exists {
		return &FunctionError{
			Type:    ErrResourceNotFound,
			Message: fmt.Sprintf("Event source mapping not found: %s", uuid),
		}
	}

	delete(s.EventSourceMappings, uuid)
	delete(s.StreamCheckpoints, uuid)

	s.saveLocked()

	return nil
}

// ListEventSourceMappings lists one page of the matching event source mappings
// in UUID order.
func (s *MemoryStorage) ListEventSourceMappings(_ context.Context, functionName, eventSourceArn, marker string, maxItems int) ([]*EventSourceMapping, string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	// Not nil, so that no match is an empty list in the response.
	mappings := []*EventSourceMapping{}

	var target string
	if functionName != "" {
		target = s.namedFunctionARNLocked(functionName)
	}

	for _, m := range s.EventSourceMappings {
		if functionName != "" && m.FunctionArn != target {
			continue
		}

		if eventSourceArn != "" && m.EventSourceArn != eventSourceArn {
			continue
		}

		mappings = append(mappings, m)
	}

	page, nextMarker := pageAfter(mappings, func(m *EventSourceMapping) string { return m.UUID },
		marker, maxItems, maxMappingsPerPage)

	for i, m := range page {
		page[i] = m.clone()
	}

	return page, nextMarker, nil
}

// UpdateEventSourceMapping updates an event source mapping.
func (s *MemoryStorage) UpdateEventSourceMapping(_ context.Context, uuid string, req *UpdateEventSourceMappingRequest) (*EventSourceMapping, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	mapping, exists := s.EventSourceMappings[uuid]
	if !exists {
		return nil, &FunctionError{
			Type:    ErrResourceNotFound,
			Message: fmt.Sprintf("Event source mapping not found: %s", uuid),
		}
	}

	updated, err := mapping.updated(req)
	if err != nil {
		return nil, err
	}

	if req.FunctionName != "" {
		fn, fnExists := s.mappingTargetLocked(req.FunctionName)
		if !fnExists {
			return nil, s.notFoundLocked(req.FunctionName)
		}

		if err := s.mappingConflictLocked(fn, mapping.EventSourceArn, uuid); err != nil {
			return nil, err
		}

		updated.FunctionArn = fn.FunctionArn
	}

	s.EventSourceMappings[uuid] = updated

	s.saveLocked()

	return updated.clone(), nil
}

// toUnixTimestamp converts time.Time to Unix timestamp as float64.
func toUnixTimestamp(t time.Time) float64 {
	return float64(t.Unix()) + float64(t.Nanosecond())/1e9
}

// mappingTargetLocked returns the function, version or alias an event source
// mapping is to invoke, under the ARN the mapping reports. The caller must
// hold s.mu.
func (s *MemoryStorage) mappingTargetLocked(functionName string) (*Function, bool) {
	fn, ok := s.resolveLocked(functionName, primaryOnly)
	if ok {
		fn.FunctionArn = s.namedFunctionARNLocked(functionName)
	}

	return fn, ok
}

// namedFunctionARNLocked returns the ARN a FunctionName stands for, whether or
// not it still exists: event source mappings outlive it. $LATEST is the
// unqualified ARN. The caller must hold s.mu.
func (s *MemoryStorage) namedFunctionARNLocked(functionName string) string {
	if fn, ok := s.Functions[functionName]; ok {
		return fn.FunctionArn
	}

	m := functionNamePattern.FindStringSubmatch(functionName)
	if m == nil {
		return functionName
	}

	region := cmp.Or(m[functionNamePattern.SubexpIndex("region")], s.region)
	account := cmp.Or(m[functionNamePattern.SubexpIndex("account")], s.accountID)
	arn := functionARN(region, account, m[functionNamePattern.SubexpIndex("name")])

	if q := m[functionNamePattern.SubexpIndex("qualifier")]; q != "" && q != latestVersion {
		return arn + ":" + q
	}

	return arn
}

// functionARN returns the ARN of a function.
func functionARN(region, account, name string) string {
	return fmt.Sprintf("arn:aws:lambda:%s:%s:function:%s", region, account, name)
}

// takesOneMapping reports whether a function reads the source through at most
// one event source mapping.
func takesOneMapping(sourceARN string) bool {
	source, err := arn.Parse(sourceARN)

	return err == nil && slices.Contains([]string{sqsService, "kinesis", "dynamodb"}, source.Service)
}

// mappingConflictLocked reports whether the function already reads from the
// source through a mapping other than except. Only queues and streams are
// checked: a Kafka or MQ source is read per topic or queue, which kumo does not
// model. The caller must hold s.mu.
func (s *MemoryStorage) mappingConflictLocked(fn *Function, sourceARN, except string) error {
	if !takesOneMapping(sourceARN) {
		return nil
	}

	for id, m := range s.EventSourceMappings {
		if id != except && m.FunctionArn == fn.FunctionArn && m.EventSourceArn == sourceARN {
			return &FunctionError{
				Type: ErrResourceConflict,
				Message: fmt.Sprintf("The event source arn (%q) and function (%q) provided mapping already exists. "+
					"Please update or delete the existing mapping with UUID %s", sourceARN, fn.FunctionName, id),
			}
		}
	}

	return nil
}
