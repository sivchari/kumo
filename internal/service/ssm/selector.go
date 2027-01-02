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
// either one alone or followed by ":" and a version. A version read through a
// reference carries the selector. The caller must hold the lock.
func (s *MemoryStorage) resolveLocked(reference string) (*Parameter, error) {
	// A name stored by an earlier version of kumo may hold a colon.
	if p, ok := s.parameterLocked(reference); ok {
		return p, nil
	}

	name, selector := s.splitReferenceLocked(reference)

	latest, ok := s.parameterLocked(name)
	if !ok {
		return nil, &ParameterError{Type: ErrParameterNotFound, Message: fmt.Sprintf("Parameter %s not found.", reference)}
	}

	if selector == "" {
		return latest, nil
	}

	versions := append(slices.Clone(s.History[latest.Name]), latest)

	i := slices.IndexFunc(versions, func(p *Parameter) bool {
		return strconv.FormatInt(p.Version, 10) == selector
	})
	if i < 0 {
		return nil, &ParameterError{Type: ErrParameterVersionNotFound, Message: fmt.Sprintf(
			"Systems Manager could not find version %s of %s. Verify the version and try again.", selector, name)}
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

	// The ARN of "/a" and of "a" is the same.
	if _, ok := s.Parameters[name]; ok {
		return name, selector
	}

	return "/" + name, selector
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

// keepVersionLocked moves a version that is about to be replaced into the
// history, dropping the oldest ones past maxVersions. The caller must hold the
// lock.
func (s *MemoryStorage) keepVersionLocked(previous *Parameter) {
	s.History[previous.Name] = append(s.History[previous.Name], previous)
	s.History[previous.Name] = s.History[previous.Name][max(len(s.History[previous.Name])-(maxVersions-1), 0):]
}
