package cloudfront

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/sivchari/kumo/internal/service"
)

const functionListMaxItems = 100

// ensureFunctionsInit lazily initialises the function map, which a
// snapshot written before the feature existed does not contain.
func (s *MemoryStorage) ensureFunctionsInit() {
	if s.Functions == nil {
		s.Functions = make(map[string]*Function)
	}
}

// CreateFunction stores a new function with only a DEVELOPMENT stage.
// Names are unique per account (FunctionAlreadyExists).
func (s *MemoryStorage) CreateFunction(_ context.Context, name string, src *FunctionSource, tags map[string]string) (*Function, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.ensureFunctionsInit()

	if _, exists := s.Functions[name]; exists {
		return nil, &Error{Code: errFunctionAlreadyExists, Message: fmt.Sprintf("A function with the name %s already exists.", name)}
	}

	version, err := newFunctionVersion(src)
	if err != nil {
		return nil, err
	}

	fn := &Function{
		Name:        name,
		ARN:         fmt.Sprintf("arn:aws:cloudfront::%s:function/%s", service.AccountID(), name),
		CreatedTime: version.LastModifiedTime,
		Stages:      map[string]*FunctionVersion{FunctionStageDevelopment: version},
	}

	if len(tags) > 0 {
		fn.Tags = maps.Clone(tags)
	}

	s.Functions[name] = fn

	s.saveLocked()

	return s.functionViewLocked(fn), nil
}

// DescribeFunction returns a copy of the function when it has the requested
// stage; a function that was never published has no LIVE stage
// (NoSuchFunctionExists).
func (s *MemoryStorage) DescribeFunction(_ context.Context, name, stage string) (*Function, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	fn, err := s.functionLocked(name)
	if err != nil {
		return nil, err
	}

	if _, ok := fn.Stages[stage]; !ok {
		return nil, &Error{Code: errNoSuchFunctionExists, Message: fmt.Sprintf("The function %s has no %s stage.", name, stage)}
	}

	return s.functionViewLocked(fn), nil
}

// ListFunctions returns the functions that have the requested stage, sorted
// by name, starting after marker and limited to maxItems; nextMarker names
// the last entry returned when more remain. Without a stage, CloudFront
// lists a published function twice, once for each stage.
func (s *MemoryStorage) ListFunctions(_ context.Context, stage, marker string, maxItems int) ([]ListedFunction, string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if maxItems <= 0 {
		maxItems = functionListMaxItems
	}

	matching := make([]ListedFunction, 0, len(s.Functions))

	for _, fn := range s.Functions {
		for has := range fn.Stages {
			if stage == "" || stage == has {
				matching = append(matching, ListedFunction{Function: fn, Stage: has})
			}
		}
	}

	page, nextMarker := pageByID(matching, func(f ListedFunction) string {
		if stage != "" {
			return f.Name
		}

		// A comma cannot be in a name and sorts before every character
		// that can, so the entries are still sorted by name.
		return f.Name + "," + f.Stage
	}, marker, maxItems)

	out := make([]ListedFunction, len(page))
	for i, f := range page {
		out[i] = ListedFunction{Function: f.cloneSummary(), Stage: f.Stage}
		out[i].Status = s.functionStatusLocked(f.Function)
	}

	return out, nextMarker, nil
}

// UpdateFunction replaces the DEVELOPMENT stage when ifMatch is its current
// ETag. The LIVE stage keeps the published code until the next
// PublishFunction.
func (s *MemoryStorage) UpdateFunction(_ context.Context, name string, src *FunctionSource, ifMatch string) (*Function, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	fn, err := s.functionForWriteLocked(name, ifMatch)
	if err != nil {
		return nil, err
	}

	version, err := newFunctionVersion(src)
	if err != nil {
		return nil, err
	}

	fn.Stages[FunctionStageDevelopment] = version

	s.saveLocked()

	return s.functionViewLocked(fn), nil
}

// PublishFunction copies the DEVELOPMENT stage to LIVE when ifMatch is the
// DEVELOPMENT ETag. CloudFront leaves the DEVELOPMENT ETag as it is and
// gives the LIVE stage the same ETag: the Terraform AWS provider's
// acceptance tests read the same value for etag and live_stage_etag after
// publishing.
func (s *MemoryStorage) PublishFunction(_ context.Context, name, ifMatch string) (*Function, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	fn, err := s.functionForWriteLocked(name, ifMatch)
	if err != nil {
		return nil, err
	}

	live := *fn.Stages[FunctionStageDevelopment]
	live.Code = slices.Clone(live.Code)
	live.LastModifiedTime = time.Now().UTC()

	fn.Stages[FunctionStageLive] = &live

	s.saveLocked()

	return s.functionViewLocked(fn), nil
}

// DeleteFunction removes the function when ifMatch is its DEVELOPMENT ETag
// and no cache behavior runs it (FunctionInUse).
func (s *MemoryStorage) DeleteFunction(_ context.Context, name, ifMatch string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	fn, err := s.functionForWriteLocked(name, ifMatch)
	if err != nil {
		return err
	}

	if id, used := s.distributionRunningFunctionLocked(fn.ARN); used {
		return &Error{Code: errFunctionInUse, Message: fmt.Sprintf("Cannot delete the function because it's attached to a cache behavior of distribution %s.", id)}
	}

	delete(s.Functions, name)

	s.saveLocked()

	return nil
}

func (s *MemoryStorage) functionLocked(name string) (*Function, error) {
	fn, ok := s.Functions[name]
	if !ok {
		return nil, &Error{Code: errNoSuchFunctionExists, Message: fmt.Sprintf("The function %s does not exist.", name)}
	}

	return fn, nil
}

// functionForWriteLocked applies the If-Match protocol: the header is
// mandatory (InvalidIfMatchVersion) and must carry the DEVELOPMENT ETag
// (PreconditionFailed).
func (s *MemoryStorage) functionForWriteLocked(name, ifMatch string) (*Function, error) {
	if err := requireIfMatch(ifMatch); err != nil {
		return nil, err
	}

	fn, err := s.functionLocked(name)
	if err != nil {
		return nil, err
	}

	if err := checkIfMatch(fn.Stages[FunctionStageDevelopment].ETag, ifMatch); err != nil {
		return nil, err
	}

	return fn, nil
}

// functionViewLocked returns a copy of fn with its current status.
func (s *MemoryStorage) functionViewLocked(fn *Function) *Function {
	out := fn.clone()
	out.Status = s.functionStatusLocked(fn)

	return out
}

func (s *MemoryStorage) functionStatusLocked(fn *Function) string {
	if _, ok := fn.Stages[FunctionStageLive]; !ok {
		return functionStatusUnpublished
	}

	if _, used := s.distributionRunningFunctionLocked(fn.ARN); used {
		return functionStatusDeployed
	}

	return functionStatusUnassociated
}

// distributionRunningFunctionLocked returns the id of a distribution with a
// default or ordered cache behavior associated with the function.
func (s *MemoryStorage) distributionRunningFunctionLocked(arn string) (string, bool) {
	return s.distributionReferencingLocked(func(b *DefaultCacheBehavior) bool {
		return slices.ContainsFunc(b.FunctionAssociations, func(a FunctionAssociation) bool { return a.FunctionARN == arn })
	})
}

// validateFunctionAssociationsLocked rejects a cache behavior whose
// function associations CloudFront would refuse (InvalidFunctionAssociation):
// an event type other than viewer-request and viewer-response, which are
// the only ones CloudFront Functions run on, an event type given twice, or
// an ARN that names no function published to the LIVE stage.
func (s *MemoryStorage) validateFunctionAssociationsLocked(config *DistributionConfig) error {
	for _, b := range config.behaviors() {
		seen := make(map[string]bool, len(b.FunctionAssociations))

		for _, a := range b.FunctionAssociations {
			if a.EventType != eventTypeViewerRequest && a.EventType != eventTypeViewerResponse {
				return invalidFunctionAssociation(fmt.Sprintf("The event type %q cannot run a CloudFront function; use %s or %s.", a.EventType, eventTypeViewerRequest, eventTypeViewerResponse))
			}

			if seen[a.EventType] {
				return invalidFunctionAssociation(fmt.Sprintf("A cache behavior can have only one function association for the event type %s.", a.EventType))
			}

			seen[a.EventType] = true

			if !s.functionPublishedLocked(a.FunctionARN) {
				return invalidFunctionAssociation(fmt.Sprintf("The function %s does not exist or is not published to the LIVE stage.", a.FunctionARN))
			}
		}
	}

	return nil
}

// validateFunctionAssociationQuantities rejects a FunctionAssociations
// without Quantity (InvalidArgument) or whose Quantity is not the number of
// its Items (InconsistentQuantities). It reads the request because the
// stored behaviors keep only the items.
func validateFunctionAssociationQuantities(config *CreateDistributionRequest) error {
	behaviors := []*DefaultCacheBehaviorXML{config.DefaultCacheBehavior}

	if config.CacheBehaviors != nil {
		for i := range config.CacheBehaviors.Items {
			behaviors = append(behaviors, &config.CacheBehaviors.Items[i].DefaultCacheBehaviorXML)
		}
	}

	for _, b := range behaviors {
		if b == nil || b.FunctionAssociations == nil {
			continue
		}

		items := 0
		if b.FunctionAssociations.Items != nil {
			items = len(b.FunctionAssociations.Items.FunctionAssociations)
		}

		if err := checkQuantity(b.FunctionAssociations.Quantity, items); err != nil {
			return err
		}
	}

	return nil
}

func (s *MemoryStorage) functionPublishedLocked(arn string) bool {
	for _, fn := range s.Functions {
		if fn.ARN == arn {
			_, live := fn.Stages[FunctionStageLive]

			return live
		}
	}

	return false
}

func invalidFunctionAssociation(message string) error {
	return &Error{Code: errInvalidFunctionAssociation, Message: message}
}

// newFunctionVersion validates src and returns it as a DEVELOPMENT version
// with a fresh ETag.
func newFunctionVersion(src *FunctionSource) (*FunctionVersion, error) {
	runtime := src.Runtime
	if runtime != functionRuntimeJS1 && runtime != functionRuntimeJS2 {
		return nil, invalidArgument(fmt.Sprintf("Runtime must be %s or %s.", functionRuntimeJS1, functionRuntimeJS2))
	}

	return &FunctionVersion{
		Runtime:          runtime,
		Comment:          src.Comment,
		Code:             slices.Clone(src.Code),
		ETag:             generateETag(),
		LastModifiedTime: time.Now().UTC(),
	}, nil
}
