package server

import (
	"context"
	"fmt"

	"github.com/sivchari/kumo/internal/service"
	"github.com/sivchari/kumo/internal/service/ec2"
	"github.com/sivchari/kumo/internal/service/ssm"
)

// wireEC2toSSM lets EC2 launch from images named by Systems Manager
// parameters.
func wireEC2toSSM(registry *service.Registry) {
	ec2Svc, ok := registry.Get("ec2")
	if !ok {
		return
	}

	ssmSvc, ok := registry.Get("ssm")
	if !ok {
		return
	}

	ec2Typed, ok := ec2Svc.(*ec2.Service)
	if !ok {
		return
	}

	ssmTyped, ok := ssmSvc.(*ssm.Service)
	if !ok {
		return
	}

	ec2Typed.SetParameterResolver(&ssmParameterResolver{storage: ssmTyped.Storage()})
}

// ssmParameterResolver adapts the SSM storage layer to the
// ec2.ParameterResolver interface.
type ssmParameterResolver struct {
	storage ssm.Storage
}

// ResolveParameter returns the parameter of the name.
func (r *ssmParameterResolver) ResolveParameter(ctx context.Context, name string) (ec2.ImageParameter, error) {
	p, err := r.storage.GetParameter(ctx, name)
	if err != nil {
		return ec2.ImageParameter{}, fmt.Errorf("failed to get parameter %s: %w", name, err)
	}

	return ec2.ImageParameter{
		Value:   p.Value,
		Version: p.Version,
		Secure:  p.Type == ssm.ParameterTypeSecureString,
	}, nil
}
