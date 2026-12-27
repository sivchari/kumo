package ecr

import (
	"fmt"
	"path"
	"regexp"
	"slices"
)

// The imageTagMutability values.
const (
	mutabilityMutable                = "MUTABLE"
	mutabilityImmutable              = "IMMUTABLE"
	mutabilityImmutableWithExclusion = "IMMUTABLE_WITH_EXCLUSION"
	mutabilityMutableWithExclusion   = "MUTABLE_WITH_EXCLUSION"
)

// The limits of the exclusion filters.
const (
	maxExclusionFilters = 5
	filterTypeWildcard  = "WILDCARD"
)

var exclusionFilterPattern = regexp.MustCompile(`^[0-9a-zA-Z._*-]{1,128}$`)

// checkTagMutability refuses, with InvalidParameterException, a setting that
// ECR does not take. The *_WITH_EXCLUSION values need exclusion filters and the
// others have none.
func checkTagMutability(mutability string, filters []ImageTagMutabilityExclusionFilter) error {
	invalid := func(format string, args ...any) error {
		return &ServiceError{Code: errInvalidParameter, Message: fmt.Sprintf(format, args...)}
	}

	switch mutability {
	case mutabilityMutable, mutabilityImmutable:
		if len(filters) > 0 {
			return invalid("imageTagMutability '%s' takes no exclusion filters", mutability)
		}
	case mutabilityImmutableWithExclusion, mutabilityMutableWithExclusion:
		if len(filters) == 0 || len(filters) > maxExclusionFilters {
			return invalid("imageTagMutability '%s' takes 1 to %d exclusion filters", mutability, maxExclusionFilters)
		}
	default:
		return invalid("The imageTagMutability '%s' is invalid", mutability)
	}

	for _, filter := range filters {
		if filter.FilterType != filterTypeWildcard || !exclusionFilterPattern.MatchString(filter.Filter) {
			return invalid("The exclusion filter '%s' of type '%s' is invalid", filter.Filter, filter.FilterType)
		}
	}

	return nil
}

// tagIsImmutable reports whether tag has to stay on the image it is on. The
// *_WITH_EXCLUSION values turn the setting round for the tags that one of the
// exclusion filters matches.
func (r *Repository) tagIsImmutable(tag string) bool {
	// A filter holds tag characters and *, for which path.Match is a plain
	// wildcard match.
	excluded := slices.ContainsFunc(r.ImageTagMutabilityExclusionFilters, func(f ImageTagMutabilityExclusionFilter) bool {
		matched, err := path.Match(f.Filter, tag)

		return err == nil && matched
	})

	switch r.ImageTagMutability {
	case mutabilityImmutable:
		return true
	case mutabilityImmutableWithExclusion:
		return !excluded
	case mutabilityMutableWithExclusion:
		return excluded
	default:
		return false
	}
}
