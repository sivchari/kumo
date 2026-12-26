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
	"sync"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws/arn"

	"github.com/sivchari/kumo/internal/service"
	"github.com/sivchari/kumo/internal/storage"
)

// Default values.
const defaultRegion = "us-east-1"

// latestVersion is the only function version kumo has: it publishes no
// versions or aliases.
const latestVersion = "$LATEST"

// Storage defines the Lambda storage interface.
type Storage interface {
	CreateFunction(ctx context.Context, req *CreateFunctionRequest) (*Function, error)
	GetFunction(ctx context.Context, name string) (*Function, error)
	GetFunctionByARN(ctx context.Context, arn string) (*Function, error)
	DeleteFunction(ctx context.Context, name string) error
	ListFunctions(ctx context.Context, marker string, maxItems int) ([]*Function, string, error)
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
	AddPermission(ctx context.Context, functionName string, stmt *PolicyStatement) error
	RemovePermission(ctx context.Context, functionName, statementID string) error
	GetPolicy(ctx context.Context, functionName string) (*ResourcePolicy, error)

	// Read-only accessors
	ListVersionsByFunction(ctx context.Context, functionName string) (*Function, error)
	ListAliases(ctx context.Context, functionName string) error
	ListFunctionEventInvokeConfigs(ctx context.Context, functionName string) error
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
	baseURL             string
	region              string
	accountID           string
	dataDir             string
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

	// Snapshots written before LastUpdateStatus existed restore it empty;
	// updates were applied synchronously then too, so backfill Successful.
	for _, fn := range s.Functions {
		if fn.LastUpdateStatus == "" {
			fn.LastUpdateStatus = "Successful"
		}
	}

	if s.EventSourceMappings == nil {
		s.EventSourceMappings = make(map[string]*EventSourceMapping)
	}

	if s.FunctionURLs == nil {
		s.FunctionURLs = make(map[string]*FunctionURLConfig)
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

func (m *EventSourceMapping) clone() *EventSourceMapping {
	out := *m

	return &out
}

// buildFunction creates a Function from a CreateFunctionRequest with defaults applied.
func (s *MemoryStorage) buildFunction(req *CreateFunctionRequest) *Function {
	codeHash := sha256.Sum256(req.Code.ZipFile)
	codeSha256 := base64.StdEncoding.EncodeToString(codeHash[:])

	timeout := req.Timeout
	if timeout == 0 {
		timeout = 3
	}

	memorySize := req.MemorySize
	if memorySize == 0 {
		memorySize = 128
	}

	packageType := req.PackageType
	if packageType == "" {
		packageType = "Zip"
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
		LastModified: time.Now().UTC(),
		State:        "Active",
		// kumo applies configuration/code updates synchronously, so the
		// last update is always complete; AWS first sets Successful when
		// creation finishes. The terraform AWS provider polls this until
		// it reaches Successful after every update.
		LastUpdateStatus: "Successful",
		PackageType:      packageType,
		Architectures:    architectures,
		Environment:      req.Environment,
		Tags:             req.Tags,
		InvokeEndpoint:   req.InvokeEndpoint,
		Code: &FunctionCode{
			ZipFile:         req.Code.ZipFile,
			S3Bucket:        req.Code.S3Bucket,
			S3Key:           req.Code.S3Key,
			S3ObjectVersion: req.Code.S3ObjectVersion,
			ImageURI:        req.Code.ImageURI,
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

// lookupLocked finds the function a FunctionName refers to. As in the
// Lambda API, it accepts the function name, the full ARN or a partial ARN.
// kumo publishes no versions or aliases, so a qualifier resolves only when
// it is $LATEST. A region or account that does not match this storage finds
// nothing. An exact key match wins, so a function whose name itself looks
// like an ARN stays reachable by that name. The caller must hold s.mu.
func (s *MemoryStorage) lookupLocked(functionName string) (*Function, bool) {
	if fn, ok := s.Functions[functionName]; ok {
		return fn, true
	}

	m := functionNamePattern.FindStringSubmatch(functionName)
	if m == nil {
		return nil, false
	}

	region := m[functionNamePattern.SubexpIndex("region")]
	account := m[functionNamePattern.SubexpIndex("account")]
	qualifier := m[functionNamePattern.SubexpIndex("qualifier")]

	if (region != "" && region != s.region) ||
		(account != "" && account != s.accountID) ||
		(qualifier != "" && qualifier != latestVersion) {
		return nil, false
	}

	fn, ok := s.Functions[m[functionNamePattern.SubexpIndex("name")]]

	return fn, ok
}

// GetFunction retrieves a Lambda function by name.
func (s *MemoryStorage) GetFunction(_ context.Context, name string) (*Function, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	fn, exists := s.lookupLocked(name)
	if !exists {
		return nil, &FunctionError{
			Type:    ErrResourceNotFound,
			Message: fmt.Sprintf("Function not found: %s", name),
		}
	}

	return fn.clone(), nil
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
	delete(s.FunctionURLs, fn.FunctionName)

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

	// Update code.
	if len(req.ZipFile) > 0 {
		fn.Code.ZipFile = req.ZipFile
		codeHash := sha256.Sum256(req.ZipFile)
		fn.CodeSha256 = base64.StdEncoding.EncodeToString(codeHash[:])
		fn.CodeSize = int64(len(req.ZipFile))
	}

	if req.S3Bucket != "" {
		fn.Code.S3Bucket = req.S3Bucket
	}

	if req.S3Key != "" {
		fn.Code.S3Key = req.S3Key
	}

	if req.S3ObjectVersion != "" {
		fn.Code.S3ObjectVersion = req.S3ObjectVersion
	}

	if req.ImageURI != "" {
		fn.Code.ImageURI = req.ImageURI
	}

	if len(req.Architectures) > 0 {
		fn.Architectures = req.Architectures
	}

	fn.LastModified = time.Now().UTC()

	s.saveLocked()

	return fn.clone(), nil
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

	if req.Description != "" {
		fn.Description = req.Description
	}

	if req.Handler != "" {
		fn.Handler = req.Handler
	}

	if req.MemorySize > 0 {
		fn.MemorySize = req.MemorySize
	}

	if req.Role != "" {
		fn.Role = req.Role
	}

	if req.Runtime != "" {
		fn.Runtime = req.Runtime
	}

	if req.Timeout > 0 {
		fn.Timeout = req.Timeout
	}

	if req.Environment != nil {
		fn.Environment = req.Environment
	}

	if req.InvokeEndpoint != "" {
		fn.InvokeEndpoint = req.InvokeEndpoint
	}

	fn.LastModified = time.Now().UTC()

	s.saveLocked()

	return fn.clone(), nil
}

// GetFunctionByARN retrieves a Lambda function by its ARN.
func (s *MemoryStorage) GetFunctionByARN(_ context.Context, arn string) (*Function, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	for _, fn := range s.Functions {
		if fn.FunctionArn == arn {
			return fn.clone(), nil
		}
	}

	return nil, &FunctionError{
		Type:    ErrResourceNotFound,
		Message: fmt.Sprintf("Function not found: %s", arn),
	}
}

// AddPermission adds a statement to a function's resource policy.
func (s *MemoryStorage) AddPermission(_ context.Context, functionName string, stmt *PolicyStatement) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	fn, exists := s.lookupLocked(functionName)
	if !exists {
		return &FunctionError{
			Type:    ErrResourceNotFound,
			Message: fmt.Sprintf("Function not found: %s", functionName),
		}
	}

	if fn.Policy == nil {
		fn.Policy = &ResourcePolicy{
			Version: "2012-10-17",
			ID:      policyID(functionName),
		}
	}

	for _, existing := range fn.Policy.Statements {
		if existing.Sid == stmt.Sid {
			return &FunctionError{
				Type:    ErrResourceConflict,
				Message: fmt.Sprintf("The statement id (%s) provided already exists. Please provide a new statement id, or remove the existing statement.", stmt.Sid),
			}
		}
	}

	fn.Policy.Statements = append(fn.Policy.Statements, stmt)

	s.saveLocked()

	return nil
}

// RemovePermission removes a statement from a function's resource policy.
func (s *MemoryStorage) RemovePermission(_ context.Context, functionName, statementID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	fn, exists := s.lookupLocked(functionName)
	if !exists {
		return &FunctionError{
			Type:    ErrResourceNotFound,
			Message: fmt.Sprintf("Function not found: %s", functionName),
		}
	}

	if fn.Policy == nil {
		return &FunctionError{
			Type:    ErrResourceNotFound,
			Message: "No policy is associated with the given resource.",
		}
	}

	for i, stmt := range fn.Policy.Statements {
		if stmt.Sid == statementID {
			fn.Policy.Statements = append(fn.Policy.Statements[:i], fn.Policy.Statements[i+1:]...)

			s.saveLocked()

			return nil
		}
	}

	return &FunctionError{
		Type:    ErrResourceNotFound,
		Message: fmt.Sprintf("Statement %s is not found in resource policy.", statementID),
	}
}

// GetPolicy returns the resource policy for a function.
func (s *MemoryStorage) GetPolicy(_ context.Context, functionName string) (*ResourcePolicy, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	fn, exists := s.lookupLocked(functionName)
	if !exists {
		return nil, &FunctionError{
			Type:    ErrResourceNotFound,
			Message: fmt.Sprintf("Function not found: %s", functionName),
		}
	}

	return fn.Policy.clone(), nil
}

// ListTags returns the tags for a function identified by its ARN.
func (s *MemoryStorage) ListTags(_ context.Context, arn string) (map[string]string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	for _, fn := range s.Functions {
		if fn.FunctionArn == arn {
			// Clone under the read lock: callers serialize the result
			// after the lock is released.
			tags := maps.Clone(fn.Tags)
			if tags == nil {
				tags = make(map[string]string)
			}

			return tags, nil
		}
	}

	return nil, &FunctionError{
		Type:    ErrResourceNotFound,
		Message: fmt.Sprintf("Function not found: %s", arn),
	}
}

// TagResource adds or overwrites tags on a function identified by its ARN.
func (s *MemoryStorage) TagResource(_ context.Context, arn string, tags map[string]string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	for _, fn := range s.Functions {
		if fn.FunctionArn == arn {
			if fn.Tags == nil {
				fn.Tags = make(map[string]string)
			}

			for k, v := range tags {
				fn.Tags[k] = v
			}

			s.saveLocked()

			return nil
		}
	}

	return &FunctionError{
		Type:    ErrResourceNotFound,
		Message: fmt.Sprintf("Function not found: %s", arn),
	}
}

// UntagResource removes tags from a function identified by its ARN.
func (s *MemoryStorage) UntagResource(_ context.Context, arn string, tagKeys []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	for _, fn := range s.Functions {
		if fn.FunctionArn == arn {
			if fn.Tags == nil {
				return nil
			}

			for _, key := range tagKeys {
				delete(fn.Tags, key)
			}

			s.saveLocked()

			return nil
		}
	}

	return &FunctionError{
		Type:    ErrResourceNotFound,
		Message: fmt.Sprintf("Function not found: %s", arn),
	}
}

// ListVersionsByFunction returns the function for version listing.
func (s *MemoryStorage) ListVersionsByFunction(_ context.Context, functionName string) (*Function, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	fn, exists := s.lookupLocked(functionName)
	if !exists {
		return nil, &FunctionError{
			Type:    ErrResourceNotFound,
			Message: fmt.Sprintf("Function not found: %s", functionName),
		}
	}

	return fn.clone(), nil
}

// ListAliases validates the function exists for alias listing.
func (s *MemoryStorage) ListAliases(_ context.Context, functionName string) error {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if _, exists := s.lookupLocked(functionName); !exists {
		return &FunctionError{
			Type:    ErrResourceNotFound,
			Message: fmt.Sprintf("Function not found: %s", functionName),
		}
	}

	return nil
}

// ListFunctionEventInvokeConfigs validates the function exists for event invoke config listing.
func (s *MemoryStorage) ListFunctionEventInvokeConfigs(_ context.Context, functionName string) error {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if _, exists := s.lookupLocked(functionName); !exists {
		return &FunctionError{
			Type:    ErrResourceNotFound,
			Message: fmt.Sprintf("Function not found: %s", functionName),
		}
	}

	return nil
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

	fn, exists := s.lookupLocked(req.FunctionName)
	if !exists {
		return nil, &FunctionError{
			Type:    ErrResourceNotFound,
			Message: fmt.Sprintf("Function not found: %s", req.FunctionName),
		}
	}

	if err := s.mappingConflictLocked(fn, req.EventSourceArn, ""); err != nil {
		return nil, err
	}

	mappingUUID := generateUUID()

	// Set defaults
	batchSize := req.BatchSize
	if batchSize == 0 {
		batchSize = 10
	}

	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}

	state := "Enabled"
	if !enabled {
		state = "Disabled"
	}

	mapping := &EventSourceMapping{
		UUID:                           mappingUUID,
		FunctionArn:                    fn.FunctionArn,
		EventSourceArn:                 req.EventSourceArn,
		State:                          state,
		BatchSize:                      batchSize,
		MaximumBatchingWindowInSeconds: req.MaximumBatchingWindowInSeconds,
		Enabled:                        &enabled,
		LastModified:                   toUnixTimestamp(time.Now().UTC()),
		LastProcessingResult:           "No records processed",
	}

	s.EventSourceMappings[mappingUUID] = mapping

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

	mapping, exists := s.EventSourceMappings[uuid]
	if !exists {
		return &FunctionError{
			Type:    ErrResourceNotFound,
			Message: fmt.Sprintf("Event source mapping not found: %s", uuid),
		}
	}

	mapping.State = "Deleting"

	delete(s.EventSourceMappings, uuid)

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

	if req.FunctionName != "" {
		fn, fnExists := s.lookupLocked(req.FunctionName)
		if !fnExists {
			return nil, &FunctionError{
				Type:    ErrResourceNotFound,
				Message: fmt.Sprintf("Function not found: %s", req.FunctionName),
			}
		}

		if err := s.mappingConflictLocked(fn, mapping.EventSourceArn, uuid); err != nil {
			return nil, err
		}

		mapping.FunctionArn = fn.FunctionArn
	}

	if req.BatchSize > 0 {
		mapping.BatchSize = req.BatchSize
	}

	if req.MaximumBatchingWindowInSeconds > 0 {
		mapping.MaximumBatchingWindowInSeconds = req.MaximumBatchingWindowInSeconds
	}

	if req.Enabled != nil {
		mapping.Enabled = req.Enabled

		if *req.Enabled {
			mapping.State = "Enabled"
		} else {
			mapping.State = "Disabled"
		}
	}

	mapping.LastModified = toUnixTimestamp(time.Now().UTC())

	s.saveLocked()

	return mapping.clone(), nil
}

// generateUUID generates a UUID for event source mapping.
func generateUUID() string {
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x",
		time.Now().UnixNano()&0xFFFFFFFF,
		time.Now().UnixNano()>>32&0xFFFF,
		0x4000|time.Now().UnixNano()>>48&0x0FFF,
		0x8000|time.Now().UnixNano()>>60&0x3FFF,
		time.Now().UnixNano()&0xFFFFFFFFFFFF)
}

// toUnixTimestamp converts time.Time to Unix timestamp as float64.
func toUnixTimestamp(t time.Time) float64 {
	return float64(t.Unix()) + float64(t.Nanosecond())/1e9
}

// namedFunctionARNLocked returns the ARN of the function a FunctionName names,
// whether or not that function still exists: event source mappings outlive it.
// The caller must hold s.mu.
func (s *MemoryStorage) namedFunctionARNLocked(functionName string) string {
	if fn, ok := s.lookupLocked(functionName); ok {
		return fn.FunctionArn
	}

	m := functionNamePattern.FindStringSubmatch(functionName)
	if m == nil {
		return functionName
	}

	region := cmp.Or(m[functionNamePattern.SubexpIndex("region")], s.region)
	account := cmp.Or(m[functionNamePattern.SubexpIndex("account")], s.accountID)

	if q := m[functionNamePattern.SubexpIndex("qualifier")]; q != "" && q != latestVersion {
		return functionName
	}

	return functionARN(region, account, m[functionNamePattern.SubexpIndex("name")])
}

// functionARN returns the ARN of a function.
func functionARN(region, account, name string) string {
	return fmt.Sprintf("arn:aws:lambda:%s:%s:function:%s", region, account, name)
}

// takesOneMapping reports whether a function reads the source through at most
// one event source mapping.
func takesOneMapping(sourceARN string) bool {
	source, err := arn.Parse(sourceARN)

	return err == nil && slices.Contains([]string{"sqs", "kinesis", "dynamodb"}, source.Service)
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
