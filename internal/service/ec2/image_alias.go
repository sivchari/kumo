package ec2

import (
	"context"
	"fmt"
	"strconv"
	"strings"
)

// ImageParameter is a Systems Manager parameter as an image alias reads it.
type ImageParameter struct {
	Value   string
	Version int64
	Secure  bool
}

// ParameterResolver reads Systems Manager parameters by name.
type ParameterResolver interface {
	ResolveParameter(ctx context.Context, name string) (ImageParameter, error)
}

// SetParameterResolver lets RunInstances resolve "resolve:ssm:" image IDs. It
// must be set before the service serves requests.
func (s *Service) SetParameterResolver(r ParameterResolver) {
	s.parameters = r
}

// ResolveImageAlias replaces an image ID of the form
// "resolve:ssm:<name>[:<version>]" with the AMI ID the parameter holds, and
// leaves any other image ID as it is. A service that launches from a launch
// template calls it on the request.
//
// kumo keeps only the latest version of a parameter and no labels, so no other
// version or label resolves; neither do parameter ARNs, nor the public
// parameters AWS provides unless they are stored in kumo.
func (s *Service) ResolveImageAlias(ctx context.Context, req *RunInstancesRequest) error {
	alias, ok := strings.CutPrefix(req.ImageID, launchImageAlias)
	if !ok {
		return nil
	}

	amiID, reason := s.imageParameterValue(ctx, alias)
	if reason != "" {
		return &Error{
			Code:    errInvalidParameter,
			Message: fmt.Sprintf("The image ID %s cannot be resolved: %s", req.ImageID, reason),
		}
	}

	req.ImageID = amiID

	return nil
}

// imageParameterValue returns the AMI ID an image alias names, or why it names
// none.
func (s *Service) imageParameterValue(ctx context.Context, alias string) (amiID, reason string) {
	if strings.HasPrefix(alias, "arn:") {
		return "", "parameter ARNs are not supported"
	}

	if s.parameters == nil {
		return "", "Systems Manager is not available"
	}

	name, version, versioned := strings.Cut(alias, ":")

	p, err := s.parameters.ResolveParameter(ctx, name)

	switch {
	case err != nil:
		return "", err.Error()
	case versioned && version != strconv.FormatInt(p.Version, 10):
		return "", "only the latest version of a parameter is kept, and no labels"
	case p.Secure:
		return "", "the parameter is a SecureString"
	case !strings.HasPrefix(p.Value, amiIDPrefix):
		return "", "the parameter does not hold an AMI ID"
	}

	return p.Value, ""
}
