package ecr

import (
	"path"
	"slices"
)

// The imageTagMutability values that keep some tags on their images. Any other
// value lets every tag move.
const (
	mutabilityImmutable              = "IMMUTABLE"
	mutabilityImmutableWithExclusion = "IMMUTABLE_WITH_EXCLUSION"
	mutabilityMutableWithExclusion   = "MUTABLE_WITH_EXCLUSION"
)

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
