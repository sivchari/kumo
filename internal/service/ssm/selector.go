package ssm

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

const (
	// maxVersions is how many versions a parameter keeps, the latest one
	// included.
	maxVersions = 100
	// arnFields is how many colon separated fields an ARN has.
	arnFields = 6
)

// resolveLocked returns the parameter a reference names: a name or an ARN,
// either one alone or followed by ":" and a version or a label. A version read
// through a reference carries the selector. The caller must hold the lock.
func (s *MemoryStorage) resolveLocked(reference string) (*Parameter, error) {
	// A name stored by an earlier version of kumo may hold a colon.
	if p, ok := s.parameterLocked(reference); ok {
		return p, nil
	}

	name, selector := s.splitReferenceLocked(reference)

	latest, ok := s.parameterLocked(name)
	if !ok {
		return nil, parameterNotFound(reference)
	}

	if selector == "" {
		return latest, nil
	}

	versions := s.versionsLocked(latest)

	// A label does not start with a number, so the two cannot be confused.
	i := slices.IndexFunc(versions, func(p *Parameter) bool {
		return strconv.FormatInt(p.Version, 10) == selector || slices.Contains(p.Labels, selector)
	})
	if i < 0 {
		return nil, versionNotFound(name, selector)
	}

	found := *versions[i]
	found.Selector = ":" + selector

	return &found, nil
}

// splitReferenceLocked splits a reference into the parameter name and the
// selector after it. A reference that is neither has no name to split off.
func (s *MemoryStorage) splitReferenceLocked(reference string) (name, selector string) {
	rest, isARN := s.trimParameterARN(reference)

	name = rest
	if i := strings.LastIndex(rest, ":"); i > 0 && i < len(rest)-1 {
		name, selector = rest[:i], rest[i+1:]
	}

	if !isARN {
		return name, selector
	}

	return s.nameInARNLocked(name), selector
}

// nameInARNLocked returns the parameter name for what follows "parameter/" in
// an ARN. The caller must hold the lock.
func (s *MemoryStorage) nameInARNLocked(rest string) string {
	// The ARN of "/a" and of "a" is the same.
	if _, ok := s.Parameters[rest]; ok {
		return rest
	}

	return "/" + rest
}

// parameterNotFound is the refusal of a parameter that is not there.
func parameterNotFound(reference string) *ParameterError {
	return &ParameterError{Type: ErrParameterNotFound, Message: fmt.Sprintf("Parameter %s not found.", reference)}
}

// versionNotFound is the refusal of a version or label a parameter does not
// have.
func versionNotFound(name, selector string) *ParameterError {
	return &ParameterError{Type: ErrParameterVersionNotFound, Message: fmt.Sprintf(
		"Systems Manager could not find version %s of %s. Verify the version and try again.", selector, name)}
}

// trimParameterARN returns what follows "parameter/" in the ARN of a parameter
// of this account and Region, or of a public one. Anything else is returned as
// it is.
func (s *MemoryStorage) trimParameterARN(reference string) (rest string, ok bool) {
	fields := strings.SplitN(reference, ":", arnFields)
	if len(fields) != arnFields || fields[0] != "arn" || fields[2] != "ssm" {
		return reference, false
	}

	if region, account := fields[3], fields[4]; (region != "" && region != s.region) ||
		(account != "" && account != s.accountID) {
		return reference, false
	}

	if rest, ok = strings.CutPrefix(fields[5], "parameter/"); !ok {
		return reference, false
	}

	return rest, true
}

// checkRoomForVersionLocked refuses another version of a parameter whose oldest
// one would have to be dropped but carries a label. The caller must hold the
// lock.
func (s *MemoryStorage) checkRoomForVersionLocked(name string) error {
	history := s.History[name]
	if len(history) < maxVersions-1 || len(history[0].Labels) == 0 {
		return nil
	}

	return &ParameterError{Type: ErrParameterVersionLimit, Message: fmt.Sprintf(
		"You attempted to create a new version of %s by calling the PutParameter API with the overwrite flag. "+
			"Version %d, the oldest version, can't be deleted because it has a label associated with it. "+
			"Move the label to another version of the parameter, and try again.", name, history[0].Version)}
}

// keepVersionLocked moves a version that is about to be replaced into the
// history, dropping the oldest ones past maxVersions. The caller must hold the
// lock.
func (s *MemoryStorage) keepVersionLocked(previous *Parameter) {
	s.History[previous.Name] = append(s.History[previous.Name], previous)
	s.History[previous.Name] = s.History[previous.Name][max(len(s.History[previous.Name])-(maxVersions-1), 0):]
}
