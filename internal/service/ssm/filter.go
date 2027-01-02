package ssm

import (
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"
)

// The keys of a ParameterFilter. A tag is named by filterTagPrefix and its key.
const (
	filterName      = "Name"
	filterType      = "Type"
	filterKeyID     = "KeyId"
	filterPath      = "Path"
	filterLabel     = "Label"
	filterTier      = "Tier"
	filterDataType  = "DataType"
	filterTagPrefix = "tag:"
)

// The options of a ParameterFilter. No option means Equals, and OneLevel for a
// Path filter.
const (
	optionEquals     = "Equals"
	optionBeginsWith = "BeginsWith"
	optionContains   = "Contains"
	optionRecursive  = "Recursive"
	optionOneLevel   = "OneLevel"
)

const (
	maxFilterKeyLength   = 132
	maxFilterValues      = 50
	maxFilterValueLength = 1024

	// defaultKeyID is the KMS key of a SecureString stored without one.
	defaultKeyID = "alias/aws/ssm"
	// resourceTypeParameter is the ResourceType of a parameter's tags.
	resourceTypeParameter = "Parameter"
)

// withLegacyFilters adds the older Filters of DescribeParameters to its
// ParameterFilters: a name matches by prefix, a type or key in full.
func withLegacyFilters(filters []ParameterFilter, legacy []ParametersFilter) ([]ParameterFilter, error) {
	for _, f := range legacy {
		option := optionEquals

		switch f.Key {
		case filterName:
			option = optionBeginsWith
		case filterType, filterKeyID:
		default:
			return nil, &ParameterError{Type: ErrInvalidFilterKey, Message: "The following filter key is not valid: " + f.Key}
		}

		// Unlike a ParameterFilter, one of these has to name its values.
		if len(f.Values) == 0 {
			return nil, &ParameterError{Type: ErrInvalidFilterValue, Message: fmt.Sprintf(
				"A filter takes 1 to %d values of 1 to %d characters: %s", maxFilterValues, maxFilterValueLength, f.Key)}
		}

		filters = append(filters, ParameterFilter{Key: f.Key, Values: f.Values, Option: option})
	}

	return filters, nil
}

// validateFilters checks the filters of DescribeParameters, or of
// GetParametersByPath when byPath is set, which takes fewer keys.
func validateFilters(filters []ParameterFilter, byPath bool) error {
	for i := range filters {
		f := &filters[i]

		options, ok := filterOptions(f.Key, byPath)
		if !ok {
			return &ParameterError{Type: ErrInvalidFilterKey, Message: "The following filter key is not valid: " + f.Key}
		}

		if f.Option != "" && !slices.Contains(options, f.Option) {
			return &ParameterError{
				Type: ErrInvalidFilterOption,
				Message: "The specified filter option isn't valid. Valid options are Equals and BeginsWith. " +
					"For Path filter, valid options are Recursive and OneLevel.",
			}
		}

		if !validFilterValues(f.Values) {
			return &ParameterError{Type: ErrInvalidFilterValue, Message: fmt.Sprintf(
				"A filter takes 1 to %d values of 1 to %d characters: %s", maxFilterValues, maxFilterValueLength, f.Key)}
		}
	}

	return nil
}

// filterOptions returns the options a filter key takes, and whether the
// operation takes the key at all.
func filterOptions(key string, byPath bool) ([]string, bool) {
	compare := []string{optionEquals, optionBeginsWith}

	switch {
	case key == filterType, key == filterKeyID:
		return compare, true
	case byPath:
		return []string{optionEquals}, key == filterLabel
	case key == filterName:
		return append(compare, optionContains), true
	case key == filterPath:
		return []string{optionRecursive, optionOneLevel}, true
	case key == filterTier, key == filterDataType:
		return compare, true
	default:
		tag, ok := strings.CutPrefix(key, filterTagPrefix)

		return compare, ok && tag != "" && utf8.RuneCountInString(key) <= maxFilterKeyLength
	}
}

// validFilterValues reports whether the values are within the documented
// limits. A filter may leave them out.
func validFilterValues(values []string) bool {
	if values == nil {
		return true
	}

	return len(values) >= 1 && len(values) <= maxFilterValues && !slices.ContainsFunc(values, func(v string) bool {
		return v == "" || utf8.RuneCountInString(v) > maxFilterValueLength
	})
}

// matchFiltersLocked reports whether a parameter matches every filter. The
// caller must hold the lock.
func (s *MemoryStorage) matchFiltersLocked(p *Parameter, filters []ParameterFilter) bool {
	for i := range filters {
		if !s.matchFilterLocked(p, &filters[i]) {
			return false
		}
	}

	return true
}

// matchFilterLocked reports whether a parameter matches any value of a valid
// filter. A filter without values matches by its tag's presence, or, for a
// filter on anything else, matches every parameter.
func (s *MemoryStorage) matchFilterLocked(p *Parameter, f *ParameterFilter) bool {
	if key, ok := strings.CutPrefix(f.Key, filterTagPrefix); ok {
		return slices.ContainsFunc(s.Tags[tagKey(resourceTypeParameter, p.Name)], func(t Tag) bool {
			return t.Key == key && (len(f.Values) == 0 || matchAny(t.Value, f))
		})
	}

	if len(f.Values) == 0 {
		return true
	}

	switch f.Key {
	case filterName:
		return matchAny(p.Name, f)
	case filterType:
		return matchAny(p.Type, f)
	case filterKeyID:
		return matchAny(p.keyID(), f)
	case filterTier:
		return matchAny(p.Tier, f)
	case filterDataType:
		return matchAny(p.DataType, f)
	case filterPath:
		return slices.ContainsFunc(f.Values, func(path string) bool {
			return matchesPath(p.Name, hierarchy(path), f.Option == optionRecursive)
		})
	case filterLabel:
		return slices.ContainsFunc(p.Labels, func(label string) bool { return matchAny(label, f) })
	default:
		return false
	}
}

// matchAny reports whether attribute matches any value of the filter.
func matchAny(attribute string, f *ParameterFilter) bool {
	return slices.ContainsFunc(f.Values, func(v string) bool {
		switch f.Option {
		case optionBeginsWith:
			return strings.HasPrefix(attribute, v)
		case optionContains:
			return strings.Contains(attribute, v)
		default:
			return attribute == v
		}
	})
}

// hierarchy returns a path with the leading and trailing slash of the
// hierarchy it names.
func hierarchy(path string) string {
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}

	if !strings.HasSuffix(path, "/") {
		path += "/"
	}

	return path
}

// keyID returns the KMS key of a SecureString parameter, and "" for another.
func (p *Parameter) keyID() string {
	switch {
	case p.Type != ParameterTypeSecureString:
		return ""
	case p.KeyID == "":
		return defaultKeyID
	default:
		return p.KeyID
	}
}
