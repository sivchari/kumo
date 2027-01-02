package ssm

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

const (
	maxNameLength        = 2048
	maxDescriptionLength = 1024
	maxHierarchyLevels   = 15
	maxBatchNames        = 10

	// publicParameterPath is where AWS publishes its public parameters.
	publicParameterPath = "/aws/service/"

	// nameRequirementsMessage is what AWS answers for a name with other
	// characters, and for one under the "ssm" prefix.
	nameRequirementsMessage = `Parameter name: can't be prefixed with "ssm" (case-insensitive). If formed as a path, ` +
		`it can consist of sub-paths divided by slash symbol; each sub-path can be formed as a mix of letters, ` +
		`numbers and the following 3 symbols .-_`
	reservedNameMessage = `Parameter name: can't be prefixed with "aws" or "ssm" (case-insensitive).`
)

var parameterNamePattern = regexp.MustCompile(`^[a-zA-Z0-9_./-]+$`)

// invalid is the ValidationException with the message.
func invalid(format string, args ...any) *ParameterError {
	return &ParameterError{Type: ErrInvalidParameterValue, Message: fmt.Sprintf(format, args...)}
}

// validatePut checks what a PutParameter request states on its own.
func validatePut(req *PutParameterRequest) error {
	types := []string{ParameterTypeSecureString, ParameterTypeStringList, ParameterTypeString}
	tiers := []string{ParameterTierStandard, ParameterTierAdvanced, ParameterTierIntelligentTier}

	if err := validateEnum("type", req.Type, types); err != nil {
		return err
	}

	if err := validateEnum("tier", req.Tier, tiers); err != nil {
		return err
	}

	if req.Description != nil && utf8.RuneCountInString(*req.Description) > maxDescriptionLength {
		return tooLong("description", maxDescriptionLength)
	}

	return validateTagKeys(req.Tags)
}

// validateEnum checks a member that takes one of the values, and may be left
// out.
func validateEnum(member, value string, values []string) error {
	if value == "" || slices.Contains(values, value) {
		return nil
	}

	return invalid("1 validation error detected: Value '%s' at '%s' failed to satisfy constraint: "+
		"Member must satisfy enum value set: [%s]", value, member, strings.Join(values, ", "))
}

// tooLong is the refusal of a member longer than its limit.
func tooLong(member string, limit int) *ParameterError {
	return invalid("1 validation error detected: Value at '%s' failed to satisfy constraint: "+
		"Member must have length less than or equal to %d", member, limit)
}

// batchNames returns the names a batch request is about, each one once and in
// the order given.
func batchNames(names []string) ([]string, error) {
	if len(names) == 0 {
		return nil, invalid("Names is required")
	}

	if len(names) > maxBatchNames {
		return nil, invalid("1 validation error detected: Value '[%s]' at 'names' failed to satisfy constraint: "+
			"Member must have length less than or equal to %d", strings.Join(names, ", "), maxBatchNames)
	}

	once := make([]string, 0, len(names))

	for _, name := range names {
		if !slices.Contains(once, name) {
			once = append(once, name)
		}
	}

	return once, nil
}

// validateNewName checks the name of a parameter about to be created. A name
// stored by an earlier version of kumo is not checked again.
//
// kumo takes names under publicParameterPath, which AWS reserves, so that a
// caller can provide the public parameters kumo does not have.
func validateNewName(name string) error {
	switch {
	case utf8.RuneCountInString(name) > maxNameLength:
		return tooLong("name", maxNameLength)
	case !parameterNamePattern.MatchString(name):
		return invalid(nameRequirementsMessage)
	case strings.Count(strings.TrimPrefix(name, "/"), "/") > maxHierarchyLevels:
		return &ParameterError{
			Type:    ErrHierarchyLevelLimit,
			Message: fmt.Sprintf("A hierarchy can have a maximum of %d levels.", maxHierarchyLevels),
		}
	case strings.HasPrefix(name, publicParameterPath):
		return nil
	default:
		return validateNamePrefix(strings.TrimPrefix(name, "/"))
	}
}

// validateNamePrefix refuses the names AWS reserves. path is the name without
// its leading slash.
func validateNamePrefix(path string) error {
	first, _, hierarchical := strings.Cut(strings.ToLower(path), "/")
	aws, ssm := strings.HasPrefix(first, "aws"), strings.HasPrefix(first, "ssm")

	switch {
	case !aws && !ssm:
		return nil
	case !hierarchical:
		return invalid(reservedNameMessage)
	case aws:
		return &ParameterError{Type: ErrAccessDenied, Message: "No access to reserved parameter name: " + path + "."}
	default:
		return invalid(nameRequirementsMessage)
	}
}

// validateVersion checks the version a put is about to store against what the
// request states.
func validateVersion(req *PutParameterRequest, param *Parameter) error {
	switch {
	case param.Type == "":
		return invalid("A parameter type is required when you create a parameter.")
	case req.KeyID != "" && param.Type != ParameterTypeSecureString:
		return invalid("KeyId is required for SecureString type parameter only.")
	case param.Tier == ParameterTierStandard && utf8.RuneCountInString(param.Value) > maxStandardValueLength:
		return invalid("Standard tier parameters support a maximum parameter value of %d characters. "+
			"To create a larger parameter value, upgrade the parameter to use the advanced-parameter tier.",
			maxStandardValueLength)
	case utf8.RuneCountInString(param.Value) > maxAdvancedValueLength:
		return invalid("The specified parameter value is too large. Advanced-tier parameters support a maximum "+
			"parameter value of %d characters.", maxAdvancedValueLength)
	default:
		return nil
	}
}
