package server

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/sivchari/kumo/internal/service"
	"github.com/sivchari/kumo/internal/service/autoscaling"
	"github.com/sivchari/kumo/internal/service/ec2"
	"github.com/sivchari/kumo/internal/service/sns"
	"github.com/sivchari/kumo/internal/service/sqs"
)

// EC2 instance attributes an Auto Scaling group lifts before it acts, as the
// protections they set do not bind it.
const (
	attributeDisableAPITermination = "disableApiTermination"
	attributeDisableAPIStop        = "disableApiStop"
	instanceStateTerminated        = "terminated"
)

var errAutoScalingDependency = errors.New("server: the service is not available")

// wireAutoScaling connects Auto Scaling to EC2, Elastic Load Balancing, SNS and
// SQS, and lets it react when EC2 stops or terminates an instance of a group.
func wireAutoScaling(registry *service.Registry) {
	svc, ok := registry.Get("autoscaling")
	if !ok {
		return
	}

	scaling, ok := svc.(*autoscaling.Service)
	if !ok {
		return
	}

	if ec2Svc, ok := lookupService[*ec2.Service](registry, "ec2"); ok {
		scaling.SetDependencies(&autoScalingCompute{storage: ec2Svc.Storage()}, nil, nil)
		ec2Svc.OnInstanceStateChange(scaling.InstancesChanged)
	}

	// Matched by its methods rather than its type: the elbv2 tests import this
	// package.
	if elbSvc, ok := registry.Get("elasticloadbalancingv2"); ok {
		if targets, ok := elbSvc.(autoscaling.LoadBalancing); ok {
			scaling.SetDependencies(nil, targets, nil)
		}
	}

	notifier := &autoScalingNotifier{}
	if snsSvc, ok := lookupService[*sns.Service](registry, "sns"); ok {
		notifier.sns = snsSvc.Storage()
	}

	if sqsSvc, ok := lookupService[*sqs.Service](registry, "sqs"); ok {
		notifier.sqs, notifier.baseURL = sqsSvc.Storage(), sqsSvc.BaseURL
	}

	scaling.SetDependencies(nil, nil, notifier)
}

// lookupService returns the registered service of the name if it has the type.
func lookupService[T service.Service](registry *service.Registry, name string) (T, bool) {
	var none T

	svc, ok := registry.Get(name)
	if !ok {
		return none, false
	}

	typed, ok := svc.(T)

	return typed, ok
}

// autoScalingCompute adapts the EC2 storage to autoscaling.Compute.
type autoScalingCompute struct {
	storage ec2.Storage
}

// ZoneNames returns the availability zones of the region.
func (c *autoScalingCompute) ZoneNames(context.Context) []string {
	return ec2.AvailabilityZoneNames()
}

// SubnetZones returns the availability zone of each subnet.
func (c *autoScalingCompute) SubnetZones(ctx context.Context, ids []string) (map[string]string, error) {
	subnets, err := c.storage.DescribeSubnets(ctx, ids, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to describe subnets: %w", err)
	}

	zones := make(map[string]string, len(subnets))
	for _, subnet := range subnets {
		zones[subnet.SubnetID] = subnet.AvailabilityZone
	}

	return zones, nil
}

// LaunchInstance runs one instance of the launch configuration.
func (c *autoScalingCompute) LaunchInstance(ctx context.Context, lc *autoscaling.LaunchConfiguration, at autoscaling.Placement, tags map[string]string) (*autoscaling.ComputeInstance, error) {
	instances, _, err := c.storage.RunInstances(ctx, runInstancesRequest(lc, at, tags))
	if err != nil {
		return nil, fmt.Errorf("failed to run an instance: %w", err)
	}

	if len(instances) != 1 {
		return nil, fmt.Errorf("%w: EC2 launched %d instances", errAutoScalingDependency, len(instances))
	}

	return computeInstance(instances[0]), nil
}

func runInstancesRequest(lc *autoscaling.LaunchConfiguration, at autoscaling.Placement, tags map[string]string) *ec2.RunInstancesRequest {
	req := &ec2.RunInstancesRequest{
		ImageID:      lc.ImageID,
		InstanceType: lc.InstanceType,
		MinCount:     1,
		MaxCount:     1,
		KeyName:      lc.KeyName,
		SubnetID:     at.SubnetID,
		PlacementAZ:  at.Zone,
		Launch: ec2.LaunchSettings{
			UserData:              lc.UserData,
			EbsOptimized:          lc.EBSOptimized,
			Monitoring:            lc.InstanceMonitoring == nil || lc.InstanceMonitoring.Enabled == nil || *lc.InstanceMonitoring.Enabled,
			Tenancy:               lc.PlacementTenancy,
			IamInstanceProfileARN: instanceProfileARNOf(lc.IAMInstanceProfile),
			Metadata:              instanceMetadata(lc.MetadataOptions),
			BlockDevices:          blockDevices(lc.BlockDeviceMappings),
			Network:               ec2.LaunchNetwork{AssociatePublicIP: lc.AssociatePublicIPAddress},
			Tags:                  ec2Tags(tags),
		},
	}

	for _, group := range lc.SecurityGroups {
		if strings.HasPrefix(group, "sg-") {
			req.SecurityGroupIDs = append(req.SecurityGroupIDs, group)
		} else {
			req.SecurityGroups = append(req.SecurityGroups, group)
		}
	}

	return req
}

func instanceProfileARNOf(profile string) string {
	if profile == "" || strings.HasPrefix(profile, "arn:") {
		return profile
	}

	return fmt.Sprintf("arn:aws:iam::%s:instance-profile/%s", service.AccountID(), profile)
}

func instanceMetadata(options *autoscaling.MetadataOptions) ec2.InstanceMetadata {
	var metadata ec2.InstanceMetadata

	if options == nil {
		return metadata
	}

	metadata.HTTPTokens = options.HTTPTokens
	metadata.HTTPEndpoint = options.HTTPEndpoint

	if options.HTTPPutResponseHopLimit != nil {
		metadata.HTTPPutResponseHops = *options.HTTPPutResponseHopLimit
	}

	return metadata
}

func blockDevices(mappings []autoscaling.BlockDeviceMapping) []ec2.BlockDeviceSpec {
	specs := make([]ec2.BlockDeviceSpec, 0, len(mappings))

	for _, mapping := range mappings {
		spec := ec2.BlockDeviceSpec{
			DeviceName:  mapping.DeviceName,
			VirtualName: mapping.VirtualName,
			NoDevice:    mapping.NoDevice != nil && *mapping.NoDevice,
		}

		if ebs := mapping.Ebs; ebs != nil {
			spec.HasEbs = true
			spec.Ebs = ec2.EbsBlockDeviceSpec{
				VolumeSize:          ebs.VolumeSize,
				VolumeType:          ebs.VolumeType,
				Iops:                ebs.IOPS,
				Throughput:          ebs.Throughput,
				Encrypted:           ebs.Encrypted,
				SnapshotID:          ebs.SnapshotID,
				DeleteOnTermination: ebs.DeleteOnTermination,
			}
		}

		specs = append(specs, spec)
	}

	return specs
}

func ec2Tags(tags map[string]string) []ec2.Tag {
	out := make([]ec2.Tag, 0, len(tags))
	for key, value := range tags {
		out = append(out, ec2.Tag{Key: key, Value: value})
	}

	slices.SortFunc(out, func(a, b ec2.Tag) int { return strings.Compare(a.Key, b.Key) })

	return out
}

func computeInstance(instance *ec2.Instance) *autoscaling.ComputeInstance {
	return &autoscaling.ComputeInstance{
		ID:               instance.InstanceID,
		State:            instance.State.Name,
		SubnetID:         instance.SubnetID,
		AvailabilityZone: instance.AvailabilityZone,
		InstanceType:     instance.InstanceType,
	}
}

// instance returns the instance, or nil if EC2 does not know it.
func (c *autoScalingCompute) instance(ctx context.Context, id string) *ec2.Instance {
	reservations, err := c.storage.DescribeInstances(ctx, []string{id})
	if err != nil {
		return nil
	}

	for _, reservation := range reservations {
		for _, instance := range reservation.Instances {
			if instance.InstanceID == id {
				return instance
			}
		}
	}

	return nil
}

// Instances returns the named instances EC2 knows.
func (c *autoScalingCompute) Instances(ctx context.Context, ids []string) map[string]*autoscaling.ComputeInstance {
	found := make(map[string]*autoscaling.ComputeInstance, len(ids))

	for _, id := range ids {
		if instance := c.instance(ctx, id); instance != nil {
			found[id] = computeInstance(instance)
		}
	}

	return found
}

// lift turns an instance protection off.
func (c *autoScalingCompute) lift(ctx context.Context, id, attribute string) error {
	update := &ec2.InstanceAttributeUpdate{Attribute: attribute, Value: strconv.FormatBool(false)}
	if err := c.storage.ModifyInstanceAttribute(ctx, id, update); err != nil {
		return fmt.Errorf("failed to lift %s of %s: %w", attribute, id, err)
	}

	return nil
}

// TerminateInstance terminates the instance, lifting its termination
// protection, which does not bind Auto Scaling.
func (c *autoScalingCompute) TerminateInstance(ctx context.Context, id string) error {
	instance := c.instance(ctx, id)
	if instance == nil || instance.State.Name == instanceStateTerminated {
		return nil
	}

	if instance.DisableAPITermination {
		if err := c.lift(ctx, id, attributeDisableAPITermination); err != nil {
			return err
		}
	}

	if _, err := c.storage.TerminateInstances(ctx, []string{id}); err != nil {
		return fmt.Errorf("failed to terminate %s: %w", id, err)
	}

	return nil
}

// StartInstance starts a stopped instance of a warm pool.
func (c *autoScalingCompute) StartInstance(ctx context.Context, id string) error {
	if _, err := c.storage.StartInstances(ctx, []string{id}); err != nil {
		return fmt.Errorf("failed to start %s: %w", id, err)
	}

	return nil
}

// StopInstance stops an instance for a warm pool.
func (c *autoScalingCompute) StopInstance(ctx context.Context, id string) error {
	if instance := c.instance(ctx, id); instance != nil && instance.DisableAPIStop {
		if err := c.lift(ctx, id, attributeDisableAPIStop); err != nil {
			return err
		}
	}

	if _, err := c.storage.StopInstances(ctx, []string{id}); err != nil {
		return fmt.Errorf("failed to stop %s: %w", id, err)
	}

	return nil
}

// LaunchConfigurationOf derives a launch configuration from an instance.
func (c *autoScalingCompute) LaunchConfigurationOf(ctx context.Context, id string) (*autoscaling.LaunchConfiguration, *autoscaling.ComputeInstance, error) {
	instance := c.instance(ctx, id)
	if instance == nil || instance.State.Name == instanceStateTerminated {
		return nil, nil, fmt.Errorf("%w: instance %s does not exist", errAutoScalingDependency, id)
	}

	monitoring, optimized := instance.MonitoringEnabled, instance.EbsOptimized
	lc := &autoscaling.LaunchConfiguration{
		ImageID:            instance.ImageID,
		InstanceType:       instance.InstanceType,
		KeyName:            instance.KeyName,
		UserData:           instance.UserData,
		IAMInstanceProfile: instance.IamInstanceProfileARN,
		EBSOptimized:       optimized,
		InstanceMonitoring: &autoscaling.InstanceMonitoring{Enabled: &monitoring},
	}

	for _, group := range instance.SecurityGroups {
		lc.SecurityGroups = append(lc.SecurityGroups, group.GroupID)
	}

	return lc, computeInstance(instance), nil
}

// TagInstances adds tags to instances.
func (c *autoScalingCompute) TagInstances(ctx context.Context, ids []string, tags map[string]string) error {
	if err := c.storage.CreateTags(ctx, ids, ec2Tags(tags)); err != nil {
		return fmt.Errorf("failed to tag instances: %w", err)
	}

	return nil
}

// UntagInstances removes the tags of the keys from instances.
func (c *autoScalingCompute) UntagInstances(ctx context.Context, ids, keys []string) error {
	tags := make([]ec2.Tag, len(keys))
	for i, key := range keys {
		tags[i] = ec2.Tag{Key: key}
	}

	if err := c.storage.DeleteTags(ctx, ids, tags); err != nil {
		return fmt.Errorf("failed to untag instances: %w", err)
	}

	return nil
}

// autoScalingNotifier delivers Auto Scaling notifications to SNS topics and
// SQS queues.
type autoScalingNotifier struct {
	sns     sns.Storage
	sqs     sqs.Storage
	baseURL func() string
}

// Notify publishes to a topic or sends to a queue.
func (n *autoScalingNotifier) Notify(ctx context.Context, targetARN, subject, body string) error {
	parts := strings.Split(targetARN, ":")

	switch {
	case strings.HasPrefix(targetARN, "arn:aws:sns:") && n.sns != nil:
		if _, err := n.sns.Publish(ctx, targetARN, body, "", subject, "", "", nil); err != nil {
			return fmt.Errorf("failed to publish to %s: %w", targetARN, err)
		}

		return nil
	case strings.HasPrefix(targetARN, "arn:aws:sqs:") && n.sqs != nil:
		queueURL := n.baseURL() + "/" + parts[len(parts)-2] + "/" + parts[len(parts)-1]
		if _, err := n.sqs.SendMessage(ctx, queueURL, body, 0, nil, "", "", sqs.WithServiceDelivery()); err != nil {
			return fmt.Errorf("failed to send to %s: %w", targetARN, err)
		}

		return nil
	default:
		return fmt.Errorf("%w: cannot notify %s", errAutoScalingDependency, targetARN)
	}
}
