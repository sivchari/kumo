package autoscaling

import "context"

// Compute is the part of EC2 an Auto Scaling group needs.
type Compute interface {
	// ZoneNames returns the availability zones of the region.
	ZoneNames(ctx context.Context) []string
	// SubnetZones returns the availability zone of each subnet. It fails if one
	// of them does not exist.
	SubnetZones(ctx context.Context, ids []string) (map[string]string, error)
	// LaunchInstance launches one instance of the launch configuration.
	LaunchInstance(ctx context.Context, lc *LaunchConfiguration, at Placement, tags map[string]string) (*ComputeInstance, error)
	// Template resolves the launch template version spec names now. A template
	// or version that does not exist fails with an *Error.
	Template(ctx context.Context, spec *LaunchTemplateSpecification) (*Template, error)
	// LaunchFromTemplate launches one instance of a launch template.
	LaunchFromTemplate(ctx context.Context, launch *TemplateLaunch, at Placement, tags map[string]string) (*ComputeInstance, error)
	// TerminateInstance terminates the instance even if it is protected from
	// termination. Terminating an unknown instance succeeds.
	TerminateInstance(ctx context.Context, id string) error
	StartInstance(ctx context.Context, id string) error
	StopInstance(ctx context.Context, id string) error
	// Instances returns the named instances that exist.
	Instances(ctx context.Context, ids []string) map[string]*ComputeInstance
	// LaunchConfigurationOf derives a launch configuration from an instance.
	LaunchConfigurationOf(ctx context.Context, instanceID string) (*LaunchConfiguration, *ComputeInstance, error)
	TagInstances(ctx context.Context, ids []string, tags map[string]string) error
	UntagInstances(ctx context.Context, ids, keys []string) error
}

// LoadBalancing is the part of Elastic Load Balancing an Auto Scaling group
// needs.
type LoadBalancing interface {
	// CheckTargetGroups fails if one of the target groups does not exist.
	CheckTargetGroups(ctx context.Context, arns []string) error
	RegisterInstance(ctx context.Context, targetGroupARN, instanceID string) error
	DeregisterInstance(ctx context.Context, targetGroupARN, instanceID string) error
}

// Notifier delivers messages to SNS topics and SQS queues.
type Notifier interface {
	Notify(ctx context.Context, targetARN, subject, body string) error
}

// ComputeInstance is what EC2 reports about an instance.
type ComputeInstance struct {
	ID               string
	State            string
	SubnetID         string
	AvailabilityZone string
	InstanceType     string
	// Spot is set for a Spot Instance.
	Spot bool
	// LaunchTemplate is the template version the instance was just launched
	// from, or nil.
	LaunchTemplate *LaunchTemplateSpecification
}

// Template is what a group checks of a launch template version.
type Template struct {
	ID   string
	Name string
	// Version is the number of the version.
	Version      string
	ImageID      string
	InstanceType string
	// Spot is set when the template requests Spot Instances.
	Spot         bool
	HostID       bool
	HostAffinity bool
}

// TemplateLaunch asks for an instance of a launch template.
type TemplateLaunch struct {
	LaunchTemplate LaunchTemplateSpecification
	// InstanceType replaces that of the template unless it is empty.
	InstanceType string
	// Spot is set by a mixed instances policy, which decides the purchase
	// option and does not allow the template to; nil leaves it to the template.
	Spot *bool
}

// LaunchSpec asks for one instance of a group.
type LaunchSpec struct {
	// LaunchConfiguration is launched when Template is nil.
	LaunchConfiguration *LaunchConfiguration
	Template            *TemplateLaunch
	// InstanceTypes are tried in order in each placement, in place of the type
	// of Template.
	InstanceTypes []string
	// Placements are tried in order until a launch succeeds.
	Placements []Placement
	Tags       map[string]string
}

// Placement is a zone and, for a group in a VPC, a subnet of it.
type Placement struct {
	Zone     string
	SubnetID string
}

// Message is a notification to deliver.
type Message struct {
	TargetARN string
	Subject   string
	Body      string
}
