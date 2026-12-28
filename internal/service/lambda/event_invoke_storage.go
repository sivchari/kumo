package lambda

import (
	"cmp"
	"context"
	"fmt"
	"strings"
	"time"
)

// The limits of the settings of asynchronous invocations, and of a page of
// them.
// https://docs.aws.amazon.com/lambda/latest/api/API_PutFunctionEventInvokeConfig.html
const (
	maxRetryAttemptsSetting      = 2
	minEventAgeSetting           = 60
	maxEventAgeSetting           = 21600
	maxDestinationLength         = 350
	maxEventInvokeConfigsPerPage = 50
)

// PutFunctionEventInvokeConfig replaces the settings of the version or alias
// functionName addresses, $LATEST when it names neither.
func (s *MemoryStorage) PutFunctionEventInvokeConfig(
	_ context.Context, functionName string, settings *FunctionEventInvokeSettings,
) (*FunctionEventInvokeConfig, error) {
	if err := settings.check(); err != nil {
		return nil, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	key, arn, err := s.eventInvokeKeyLocked(functionName)
	if err != nil {
		return nil, err
	}

	config := &FunctionEventInvokeConfig{
		FunctionArn:                 arn,
		LastModified:                time.Now().UTC(),
		FunctionEventInvokeSettings: *settings,
	}
	config.DestinationConfig = mergedDestinations(nil, settings.DestinationConfig)
	s.EventInvokeConfigs[key] = config

	s.saveLocked()

	return config.clone(), nil
}

// UpdateFunctionEventInvokeConfig changes the settings that settings names and
// leaves the others of an existing config.
func (s *MemoryStorage) UpdateFunctionEventInvokeConfig(
	_ context.Context, functionName string, settings *FunctionEventInvokeSettings,
) (*FunctionEventInvokeConfig, error) {
	if err := settings.check(); err != nil {
		return nil, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	key, config, err := s.eventInvokeConfigLocked(functionName)
	if err != nil {
		return nil, err
	}

	updated := config.clone()
	updated.LastModified = time.Now().UTC()
	updated.MaximumRetryAttempts = cmp.Or(settings.MaximumRetryAttempts, updated.MaximumRetryAttempts)
	updated.MaximumEventAgeInSeconds = cmp.Or(settings.MaximumEventAgeInSeconds, updated.MaximumEventAgeInSeconds)
	updated.DestinationConfig = mergedDestinations(updated.DestinationConfig, settings.DestinationConfig)
	s.EventInvokeConfigs[key] = updated

	s.saveLocked()

	return updated.clone(), nil
}

// GetFunctionEventInvokeConfig returns the settings of the version or alias
// functionName addresses.
func (s *MemoryStorage) GetFunctionEventInvokeConfig(
	_ context.Context, functionName string,
) (*FunctionEventInvokeConfig, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	_, config, err := s.eventInvokeConfigLocked(functionName)
	if err != nil {
		return nil, err
	}

	return config.clone(), nil
}

// DeleteFunctionEventInvokeConfig removes the settings of the version or alias
// functionName addresses.
func (s *MemoryStorage) DeleteFunctionEventInvokeConfig(_ context.Context, functionName string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	key, _, err := s.eventInvokeConfigLocked(functionName)
	if err != nil {
		return err
	}

	delete(s.EventInvokeConfigs, key)
	s.saveLocked()

	return nil
}

// ListFunctionEventInvokeConfigs returns the settings of every version and
// alias of a function that has its own, in no particular order.
func (s *MemoryStorage) ListFunctionEventInvokeConfigs(
	_ context.Context, functionName string,
) ([]*FunctionEventInvokeConfig, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	fn, ok := s.lookupLocked(functionName)
	if !ok {
		return nil, s.notFoundLocked(functionName)
	}

	var configs []*FunctionEventInvokeConfig

	for key, config := range s.EventInvokeConfigs {
		if strings.HasPrefix(key, fn.FunctionName+":") {
			configs = append(configs, config.clone())
		}
	}

	return configs, nil
}

// eventInvokeKeyLocked returns the key of the settings of what functionName
// addresses, and the ARN they are reported with. The caller must hold s.mu.
func (s *MemoryStorage) eventInvokeKeyLocked(functionName string) (string, string, error) {
	fn, qualifier, ok := s.addressLocked(functionName)
	if !ok {
		return "", "", s.notFoundLocked(functionName)
	}

	qualifier = cmp.Or(qualifier, latestVersion)

	if _, ok := s.qualifiedLocked(fn, qualifier, primaryOnly); !ok {
		return "", "", s.notFoundLocked(functionName)
	}

	return fn.FunctionName + ":" + qualifier, fn.FunctionArn + ":" + qualifier, nil
}

// eventInvokeConfigLocked returns the stored settings of what functionName
// addresses and their key. The caller must hold s.mu.
func (s *MemoryStorage) eventInvokeConfigLocked(functionName string) (string, *FunctionEventInvokeConfig, error) {
	key, arn, err := s.eventInvokeKeyLocked(functionName)
	if err != nil {
		return "", nil, err
	}

	config, ok := s.EventInvokeConfigs[key]
	if !ok {
		return "", nil, &FunctionError{
			Type:    ErrResourceNotFound,
			Message: fmt.Sprintf("The function %s doesn't have an EventInvokeConfig", arn),
		}
	}

	return key, config, nil
}

// clone returns a copy of c. Its settings are only ever replaced as a whole,
// so they stay shared.
func (c *FunctionEventInvokeConfig) clone() *FunctionEventInvokeConfig {
	out := *c

	return &out
}

// mergedDestinations returns current with the destinations update names, one
// given empty removing what was there. Both destinations of the result are set,
// as the API reports them.
func mergedDestinations(current, update *DestinationConfig) *DestinationConfig {
	merged := DestinationConfig{OnSuccess: &Destination{}, OnFailure: &Destination{}}
	if current != nil {
		merged = *current
	}

	if update == nil {
		return &merged
	}

	if update.OnSuccess != nil {
		merged.OnSuccess = update.OnSuccess
	}

	if update.OnFailure != nil {
		merged.OnFailure = update.OnFailure
	}

	return &merged
}

// check refuses settings outside their limits and destinations of a kind
// asynchronous invocations cannot send to.
func (s *FunctionEventInvokeSettings) check() error {
	if err := checkRange("MaximumRetryAttempts", s.MaximumRetryAttempts, 0, maxRetryAttemptsSetting); err != nil {
		return err
	}

	err := checkRange("MaximumEventAgeInSeconds", s.MaximumEventAgeInSeconds, minEventAgeSetting, maxEventAgeSetting)
	if err != nil {
		return err
	}

	config := s.DestinationConfig
	if config == nil {
		return nil
	}

	if err := checkInvokeDestination(config.OnSuccess, true); err != nil {
		return err
	}

	return checkInvokeDestination(config.OnFailure, false)
}

// checkInvokeDestination refuses a destination that is not the ARN of a Lambda
// function, a standard SQS queue or SNS topic, an EventBridge event bus or, for
// failed invocations only, an S3 bucket. An empty one is none.
func checkInvokeDestination(destination *Destination, onSuccess bool) error {
	if destination == nil || destination.Destination == "" {
		return nil
	}

	value := destination.Destination
	// arn:partition:service:region:account:resource
	parts := strings.SplitN(value, ":", 6)

	valid := false

	if len(value) <= maxDestinationLength && len(parts) == 6 && parts[0] == "arn" && parts[5] != "" {
		resource := parts[5]

		switch parts[2] {
		case "sqs", "sns":
			// A colon or a suffix of .fifo makes it something else than a
			// standard queue or topic.
			valid = !strings.Contains(resource, ":") && !strings.HasSuffix(resource, ".fifo")
		case sigV4Service:
			valid = strings.HasPrefix(resource, "function:")
		case "events":
			valid = strings.HasPrefix(resource, "event-bus/")
		case "s3":
			valid = !onSuccess
		}
	}

	if valid {
		return nil
	}

	return &FunctionError{
		Type:    ErrInvalidParameterValue,
		Message: fmt.Sprintf("The provided destination config DestinationArn %s is invalid.", value),
	}
}
