package lambda

import (
	"cmp"
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
)

const maxAliasNameLength = 128

// aliasNamePattern is the alias Name pattern of the Lambda API, which also
// refuses a name of digits only.
var aliasNamePattern = regexp.MustCompile(`^[a-zA-Z0-9-_]+$`)

// maxDescriptionLength is the longest Description of a function, version or
// alias.
const maxDescriptionLength = 256

// aliasVersionPattern is the FunctionVersion pattern of the alias APIs.
var aliasVersionPattern = regexp.MustCompile(`^(\$LATEST(\.PUBLISHED)?|\d+)$`)

// checkDescription refuses a Description longer than the API accepts.
func checkDescription(description string) error {
	if utf8.RuneCountInString(description) <= maxDescriptionLength {
		return nil
	}

	return &FunctionError{
		Type:    ErrInvalidParameterValue,
		Message: fmt.Sprintf("Description must be at most %d characters", maxDescriptionLength),
	}
}

// checkFunctionVersion refuses a FunctionVersion that does not have the form
// of one.
func checkFunctionVersion(version string) error {
	if aliasVersionPattern.MatchString(version) {
		return nil
	}

	return &FunctionError{Type: ErrInvalidParameterValue, Message: "Invalid FunctionVersion: " + version}
}

// functionAlias is a stored alias: what the alias APIs report and the policy
// attached to it.
type functionAlias struct {
	AliasConfiguration

	Policy *ResourcePolicy `json:"policy,omitempty"`
}

// describe returns a copy of the alias for a caller. The routing configuration
// stays shared: it is only ever replaced as a whole.
func (a *functionAlias) describe() *AliasConfiguration {
	out := a.AliasConfiguration

	return &out
}

// invokes reports whether the alias can reach a version: its own one or the
// one its routing weights.
func (a *functionAlias) invokes(version string) bool {
	if a.FunctionVersion == version {
		return true
	}

	if a.RoutingConfig == nil {
		return false
	}

	_, weighted := a.RoutingConfig.AdditionalVersionWeights[version]

	return weighted
}

// versionFor returns the version a draw in [0,1) reaches: the additional
// version for its share of the draws, the alias's own one otherwise.
func (a *functionAlias) versionFor(draw float64) string {
	if a.RoutingConfig != nil {
		for version, weight := range a.RoutingConfig.AdditionalVersionWeights {
			if draw < weight {
				return version
			}
		}
	}

	return a.FunctionVersion
}

// CreateAlias adds an alias to a function.
func (s *MemoryStorage) CreateAlias(_ context.Context, functionName string, req *CreateAliasRequest) (*AliasConfiguration, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	fn, ok := s.lookupLocked(functionName)
	if !ok {
		return nil, s.notFoundLocked(functionName)
	}

	if len(req.Name) > maxAliasNameLength || !aliasNamePattern.MatchString(req.Name) || isVersionNumber(req.Name) {
		return nil, &FunctionError{Type: ErrInvalidParameterValue, Message: "Invalid alias name: " + req.Name}
	}

	if req.FunctionVersion == "" {
		return nil, &FunctionError{Type: ErrInvalidParameterValue, Message: "FunctionVersion is required"}
	}

	if err := checkDescription(req.Description); err != nil {
		return nil, err
	}

	routing := normalizeRouting(req.RoutingConfig)
	if err := s.checkAliasTargetLocked(fn, req.FunctionVersion, routing); err != nil {
		return nil, err
	}

	rel := s.releasesLocked(fn.FunctionName)
	if existing, ok := rel.Aliases[req.Name]; ok {
		return nil, &FunctionError{Type: ErrResourceConflict, Message: "Alias already exists: " + existing.AliasArn}
	}

	if rel.Aliases == nil {
		rel.Aliases = make(map[string]*functionAlias)
	}

	alias := &functionAlias{AliasConfiguration: AliasConfiguration{
		Name:            req.Name,
		AliasArn:        fn.FunctionArn + ":" + req.Name,
		FunctionVersion: req.FunctionVersion,
		Description:     req.Description,
		RevisionID:      uuid.NewString(),
		RoutingConfig:   routing,
	}}
	rel.Aliases[req.Name] = alias

	s.saveLocked()

	return alias.describe(), nil
}

// GetAlias returns an alias of a function.
func (s *MemoryStorage) GetAlias(_ context.Context, functionName, name string) (*AliasConfiguration, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	alias, _, err := s.namedAliasLocked(functionName, name)
	if err != nil {
		return nil, err
	}

	return alias.describe(), nil
}

// UpdateAlias applies the present fields of req to an alias. A routing
// configuration replaces the previous one; an empty one removes it.
func (s *MemoryStorage) UpdateAlias(_ context.Context, functionName, name string, req *UpdateAliasRequest) (*AliasConfiguration, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	alias, fn, err := s.namedAliasLocked(functionName, name)
	if err != nil {
		return nil, err
	}

	if err := checkRevision(alias.RevisionID, req.RevisionID, readFunction); err != nil {
		return nil, err
	}

	if req.Description != nil {
		if err := checkDescription(*req.Description); err != nil {
			return nil, err
		}
	}

	version := cmp.Or(req.FunctionVersion, alias.FunctionVersion)

	routing := alias.RoutingConfig
	if req.RoutingConfig != nil {
		routing = normalizeRouting(req.RoutingConfig)
	}

	if err := s.checkAliasTargetLocked(fn, version, routing); err != nil {
		return nil, err
	}

	alias.FunctionVersion, alias.RoutingConfig = version, routing

	if req.Description != nil {
		alias.Description = *req.Description
	}

	alias.RevisionID = uuid.NewString()

	s.saveLocked()

	return alias.describe(), nil
}

// DeleteAlias removes an alias with its policy and function URL. Deleting one
// that does not exist succeeds.
func (s *MemoryStorage) DeleteAlias(_ context.Context, functionName, name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	fn, ok := s.lookupLocked(functionName)
	if !ok {
		return s.notFoundLocked(functionName)
	}

	if s.aliasLocked(fn.FunctionName, name) != nil {
		delete(s.Releases[fn.FunctionName].Aliases, name)
		delete(s.FunctionURLs, fn.FunctionName+":"+name)
		delete(s.EventInvokeConfigs, fn.FunctionName+":"+name)
		s.saveLocked()
	}

	return nil
}

// ListAliases returns the aliases of a function, in no particular order. A
// functionVersion keeps those that invoke it.
func (s *MemoryStorage) ListAliases(_ context.Context, functionName, functionVersion string) ([]*AliasConfiguration, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	fn, ok := s.lookupLocked(functionName)
	if !ok {
		return nil, s.notFoundLocked(functionName)
	}

	if functionVersion != "" {
		if err := checkFunctionVersion(functionVersion); err != nil {
			return nil, err
		}
	}

	// Not nil, so that no alias is an empty list in the response.
	aliases := []*AliasConfiguration{}

	if rel, ok := s.Releases[fn.FunctionName]; ok {
		for _, alias := range rel.Aliases {
			if functionVersion == "" || alias.invokes(functionVersion) {
				aliases = append(aliases, alias.describe())
			}
		}
	}

	return aliases, nil
}

// aliasLocked returns the stored alias of a function, or nil. The caller must
// hold s.mu.
func (s *MemoryStorage) aliasLocked(functionName, name string) *functionAlias {
	if rel, ok := s.Releases[functionName]; ok {
		return rel.Aliases[name]
	}

	return nil
}

// namedAliasLocked returns an alias and its function, or the not-found error.
// The caller must hold s.mu.
func (s *MemoryStorage) namedAliasLocked(functionName, name string) (*functionAlias, *Function, error) {
	fn, ok := s.lookupLocked(functionName)
	if !ok {
		return nil, nil, s.notFoundLocked(functionName)
	}

	alias := s.aliasLocked(fn.FunctionName, name)
	if alias == nil {
		return nil, nil, &FunctionError{Type: ErrResourceNotFound, Message: "Alias not found: " + fn.FunctionArn + ":" + name}
	}

	return alias, fn, nil
}

// referencingAliasesLocked returns the names of the aliases that send requests
// to a version. The caller must hold s.mu.
func (s *MemoryStorage) referencingAliasesLocked(functionName, version string) []string {
	var names []string

	if rel, ok := s.Releases[functionName]; ok {
		for name, alias := range rel.Aliases {
			if alias.invokes(version) {
				names = append(names, name)
			}
		}
	}

	slices.Sort(names)

	return names
}

// versionInUse is the refusal to delete a version aliases send requests to.
func versionInUse(version string, aliases []string) error {
	return &FunctionError{
		Type: ErrResourceConflict,
		Message: fmt.Sprintf("Unable to delete version %s, it is referenced by alias(es): %s.",
			version, strings.Join(aliases, ", ")),
	}
}

// checkAliasTargetLocked refuses an alias that would not point at versions of
// fn it can route between. The caller must hold s.mu.
func (s *MemoryStorage) checkAliasTargetLocked(fn *Function, version string, routing *AliasRoutingConfiguration) error {
	if err := checkFunctionVersion(version); err != nil {
		return err
	}

	primary, ok := s.versionLocked(fn, version)
	if !ok {
		return &FunctionError{Type: ErrResourceNotFound, Message: "Function not found: " + fn.FunctionArn + ":" + version}
	}

	if routing == nil {
		return nil
	}

	if len(routing.AdditionalVersionWeights) > 1 {
		return invalidRouting("only one additional version can be weighted")
	}

	for additional, weight := range routing.AdditionalVersionWeights {
		if version == latestVersion || additional == latestVersion {
			return invalidRouting("$LATEST cannot be weighted")
		}

		if err := checkFunctionVersion(additional); err != nil {
			return err
		}

		if additional == version {
			return invalidRouting("the additional version must differ from the function version")
		}

		if weight < 0 || weight > 1 {
			return invalidRouting("the weight must be between 0.0 and 1.0")
		}

		other, ok := s.versionLocked(fn, additional)
		if !ok {
			return &FunctionError{Type: ErrResourceNotFound, Message: "Function not found: " + fn.FunctionArn + ":" + additional}
		}

		if other.Role != primary.Role {
			return invalidRouting("both versions must have the same execution role")
		}
	}

	return nil
}

func invalidRouting(reason string) error {
	return &FunctionError{Type: ErrInvalidParameterValue, Message: "Invalid routing configuration: " + reason}
}

// normalizeRouting returns nil for a configuration that weights nothing.
func normalizeRouting(routing *AliasRoutingConfiguration) *AliasRoutingConfiguration {
	if routing == nil || len(routing.AdditionalVersionWeights) == 0 {
		return nil
	}

	return routing
}
