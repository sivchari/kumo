package ssm

import (
	"fmt"
	"time"
)

// publicParameterVersion is the version kumo reports for every public
// parameter. AWS numbers them by publication, which kumo has no history of.
const publicParameterVersion = 1

// PublicParameterSource provides the public parameters AWS publishes under
// /aws/service/.
type PublicParameterSource interface {
	PublicParameter(name string) (value string, modified time.Time, ok bool)
}

// SetPublicParameters lets the storage answer GetParameter and GetParameters
// with public parameters. It must be set before the service serves requests.
//
// DescribeParameters and GetParametersByPath do not list them.
func (s *MemoryStorage) SetPublicParameters(source PublicParameterSource) {
	s.public = source
}

// publicParameter returns the public parameter of the name, if there is one.
func (s *MemoryStorage) publicParameter(name string) (*Parameter, bool) {
	if s.public == nil {
		return nil, false
	}

	value, modified, ok := s.public.PublicParameter(name)
	if !ok {
		return nil, false
	}

	return &Parameter{
		Name:             name,
		Type:             ParameterTypeString,
		Value:            value,
		Version:          publicParameterVersion,
		LastModifiedDate: modified,
		// A public parameter belongs to no account.
		ARN:      fmt.Sprintf("arn:aws:ssm:%s::parameter%s", s.region, name),
		DataType: dataTypeText,
		Tier:     ParameterTierStandard,
	}, true
}

// parameterLocked returns the parameter of the name: the public one if AWS
// publishes it, else the account's own.
func (s *MemoryStorage) parameterLocked(name string) (*Parameter, bool) {
	if p, ok := s.publicParameter(name); ok {
		return p, true
	}

	p, ok := s.Parameters[name]

	return p, ok
}
