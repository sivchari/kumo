package ssm

import (
	"cmp"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

// The longest value, in characters, that each tier holds.
const (
	maxStandardValueLength = 4 * 1024
	maxAdvancedValueLength = 8 * 1024
)

const tierDowngradeMessage = "This parameter uses the advanced-parameter tier. You can't downgrade a parameter " +
	"from the advanced-parameter tier to the standard-parameter tier. If necessary, you can delete the advanced " +
	"parameter and recreate it as a standard parameter."

// refusePut returns why PutParameter refuses the request, if it does. exists
// reports whether the parameter is already there.
func refusePut(req *PutParameterRequest, exists bool) error {
	switch {
	case req.Overwrite && len(req.Tags) > 0:
		return &ParameterError{
			Type: ErrInvalidParameterValue,
			Message: "Invalid request: tags and overwrite can't be used together. To create a parameter with tags, " +
				"please remove overwrite flag. To update tags for an existing parameter, please use " +
				"AddTagsToResource or RemoveTagsFromResource.",
		}
	case exists && !req.Overwrite:
		return &ParameterError{
			Type:    ErrParameterAlreadyExists,
			Message: "The parameter already exists. To overwrite this value, set the overwrite option in the request to true.",
		}
	default:
		return nil
	}
}

// nextVersion returns the version a put stores: what the request states, and
// what it leaves out from the version it overwrites. previous is nil for a new
// parameter.
func (s *MemoryStorage) nextVersion(req *PutParameterRequest, previous *Parameter) (*Parameter, error) {
	var base Parameter
	if previous != nil {
		base = *previous
	}

	tier, err := resolveTier(req, base.Tier)
	if err != nil {
		return nil, err
	}

	param := &Parameter{
		Name:             req.Name,
		Type:             cmp.Or(req.Type, base.Type),
		Value:            req.Value,
		Version:          base.Version + 1,
		LastModifiedDate: time.Now().UTC(),
		ARN:              fmt.Sprintf("arn:aws:ssm:%s:%s:parameter/%s", s.region, s.accountID, strings.TrimPrefix(req.Name, "/")),
		DataType:         cmp.Or(req.DataType, base.DataType, dataTypeText),
		Tier:             tier,
		Description:      base.Description,
		KeyID:            req.KeyID,
	}

	if req.Description != nil {
		param.Description = *req.Description
	}

	keepKeyID(param, previous)

	return param, validateVersion(req, param)
}

// resolveTier returns the tier of the version a put stores, where stored is the
// tier of the version it overwrites, if any. An advanced parameter stays one.
func resolveTier(req *PutParameterRequest, stored string) (string, error) {
	tier := cmp.Or(req.Tier, stored, ParameterTierStandard)

	if tier == ParameterTierIntelligentTier {
		tier = ParameterTierStandard
		if stored == ParameterTierAdvanced || utf8.RuneCountInString(req.Value) > maxStandardValueLength {
			tier = ParameterTierAdvanced
		}
	}

	if stored == ParameterTierAdvanced && tier != ParameterTierAdvanced {
		return "", &ParameterError{Type: ErrInvalidParameterValue, Message: tierDowngradeMessage}
	}

	return tier, nil
}

// keepKeyID gives a SecureString that names no KMS key the one of the version
// it overwrites, when that was a SecureString too.
func keepKeyID(param, previous *Parameter) {
	if previous != nil && param.KeyID == "" &&
		param.Type == ParameterTypeSecureString && previous.Type == ParameterTypeSecureString {
		param.KeyID = previous.KeyID
	}
}
