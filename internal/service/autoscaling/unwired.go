package autoscaling

import (
	"context"
	"errors"
)

var errUnwired = errors.New("autoscaling: the service it depends on is not available")

// unwired stands in for the dependencies of a service that has none.
type unwired struct{}

var (
	_ Compute       = unwired{}
	_ LoadBalancing = unwired{}
	_ Notifier      = unwired{}
)

func (unwired) ZoneNames(context.Context) []string { return nil }

func (unwired) SubnetZones(context.Context, []string) (map[string]string, error) {
	return nil, errUnwired
}

func (unwired) LaunchInstance(context.Context, *LaunchConfiguration, Placement, map[string]string) (*ComputeInstance, error) {
	return nil, errUnwired
}

func (unwired) Template(context.Context, *LaunchTemplateSpecification) (*Template, error) {
	return nil, errUnwired
}

func (unwired) LaunchFromTemplate(context.Context, *TemplateLaunch, Placement, map[string]string) (*ComputeInstance, error) {
	return nil, errUnwired
}

func (unwired) TerminateInstance(context.Context, string) error { return errUnwired }

func (unwired) StartInstance(context.Context, string) error { return errUnwired }

func (unwired) StopInstance(context.Context, string) error { return errUnwired }

func (unwired) Instances(context.Context, []string) map[string]*ComputeInstance { return nil }

func (unwired) LaunchConfigurationOf(context.Context, string) (*LaunchConfiguration, *ComputeInstance, error) {
	return nil, nil, errUnwired
}

func (unwired) TagInstances(context.Context, []string, map[string]string) error { return errUnwired }

func (unwired) UntagInstances(context.Context, []string, []string) error { return errUnwired }

func (unwired) CheckTargetGroups(context.Context, []string) error { return errUnwired }

func (unwired) RegisterInstance(context.Context, string, string) error { return errUnwired }

func (unwired) DeregisterInstance(context.Context, string, string) error { return errUnwired }

func (unwired) Notify(context.Context, string, string, string) error { return errUnwired }
