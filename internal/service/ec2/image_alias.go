package ec2

import (
	"context"
	"fmt"
	"strings"
)

// ImageParameter is a Systems Manager parameter as an image alias reads it.
type ImageParameter struct {
	Value  string
	Secure bool
}

// ParameterResolver reads Systems Manager parameters by name, which may be
// followed by a version.
type ParameterResolver interface {
	ResolveParameter(ctx context.Context, name string) (ImageParameter, error)
}

// SetParameterResolver lets RunInstances resolve "resolve:ssm:" image IDs. It
// must be set before the service serves requests.
func (s *Service) SetParameterResolver(r ParameterResolver) {
	s.parameters = r
}

// publicParameterPath is where AWS publishes its public parameters.
const publicParameterPath = "/aws/service/"

// ResolveImageAlias replaces an image ID of the form
// "resolve:ssm:<name>[:<version>]" with the AMI ID the parameter holds, and
// leaves any other image ID as it is. A service that launches from a launch
// template calls it on the request.
//
// No parameter ARN resolves other than a public parameter's. An alias of a
// public parameter that does not resolve stays the image ID instead of
// failing: AWS publishes many more than kumo answers, and launches using them
// are common.
func (s *Service) ResolveImageAlias(ctx context.Context, req *RunInstancesRequest) error {
	alias, ok := strings.CutPrefix(req.ImageID, launchImageAlias)
	if !ok {
		return nil
	}

	alias = publicParameterName(alias)

	amiID, reason := s.imageParameterValue(ctx, alias)
	if reason != "" {
		if strings.HasPrefix(alias, publicParameterPath) {
			return nil
		}

		return &Error{
			Code:    errInvalidParameter,
			Message: fmt.Sprintf("The image ID %s cannot be resolved: %s", req.ImageID, reason),
		}
	}

	req.ImageID = amiID

	return nil
}

// publicParameterName returns the name in the ARN of a public parameter, which
// carries no account ID, and any other alias as it is.
func publicParameterName(alias string) string {
	if !strings.HasPrefix(alias, "arn:") {
		return alias
	}

	_, name, ok := strings.Cut(alias, "::parameter")
	if !ok || !strings.HasPrefix(name, publicParameterPath) {
		return alias
	}

	return name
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

	p, err := s.parameters.ResolveParameter(ctx, alias)

	switch {
	case err != nil:
		return "", err.Error()
	case p.Secure:
		return "", "the parameter is a SecureString"
	case !strings.HasPrefix(p.Value, amiIDPrefix):
		return "", "the parameter does not hold an AMI ID"
	}

	return p.Value, ""
}
