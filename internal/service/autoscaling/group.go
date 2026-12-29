package autoscaling

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/sivchari/kumo/internal/service"
)

// Health check types.
const (
	healthCheckEC2        = "EC2"
	healthCheckELB        = "ELB"
	healthCheckEBS        = "EBS"
	healthCheckVPCLattice = "VPC_LATTICE"
)

// Deletion protection levels.
const (
	protectNone          = "none"
	protectForceDeletion = "prevent-force-deletion"
	protectAllDeletion   = "prevent-all-deletion"
)

const (
	defaultCooldown         = 300
	minInstanceLifetime     = 86400
	maxGroupNameLength      = 255
	capacityTypeUnits       = "units"
	distributionBestEffort  = "balanced-best-effort"
	terminationPolicyOption = "TerminationPolicies"
)

// Bounds of the percentages of an instance maintenance policy.
const (
	clearPercentage  = -1
	maxMinHealthy    = 100
	minMaxHealthy    = 100
	maxMaxHealthy    = 200
	maxHealthySpread = 100
)

// NewGroup is a CreateAutoScalingGroup request with what it names in EC2
// resolved.
type NewGroup struct {
	Request *CreateAutoScalingGroupRequest
	Network Network
	// LaunchConfiguration is the one derived from InstanceID, or nil.
	LaunchConfiguration *LaunchConfiguration
}

// GroupChange is an UpdateAutoScalingGroup request with what it names in EC2
// resolved.
type GroupChange struct {
	Settings *GroupSettings
	Network  Network
}

// Network is what EC2 knows about the subnets and zones of a group.
type Network struct {
	// SubnetZones maps each subnet of the group to its availability zone.
	SubnetZones map[string]string
	// Zones are the availability zones of the region.
	Zones []string
}

// DeletedGroup is what deleting a group or a warm pool leaves to clean up.
type DeletedGroup struct {
	InstanceIDs     []string
	TargetGroupARNs []string
}

// CreateGroup creates a group. Its instances are launched by NextStep.
func (m *MemoryStorage) CreateGroup(_ context.Context, in *NewGroup) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	req := in.Request

	if err := m.checkNewGroupLocked(req.AutoScalingGroupName); err != nil {
		return err
	}

	r, err := m.buildGroupLocked(in)
	if err != nil {
		return err
	}

	if lc := in.LaunchConfiguration; lc != nil {
		if err := m.checkNewLaunchConfigurationLocked(lc.LaunchConfigurationName); err != nil {
			return err
		}

		m.storeLaunchConfigurationLocked(lc)
		r.Group.LaunchConfigurationName = lc.LaunchConfigurationName
	}

	if err := m.checkLaunchSourceLocked(&r.Group); err != nil {
		return err
	}

	r.Cause = fmt.Sprintf("At %s a user request created an AutoScalingGroup changing the desired capacity from 0 to %d.",
		m.now().Format(time.RFC3339), r.Group.DesiredCapacity)
	m.GroupRecords[req.AutoScalingGroupName] = r
	m.saveLocked()

	return nil
}

// checkLaunchSourceLocked checks that g has something to launch from. Launch
// templates are checked before the storage is asked, as EC2 holds them.
func (m *MemoryStorage) checkLaunchSourceLocked(g *Group) error {
	if templateOf(g) != nil {
		return nil
	}

	if g.LaunchConfigurationName == "" {
		return validationError("Valid requests must contain either %s parameter.", sourceMembers)
	}

	if _, ok := m.LaunchConfigurations[g.LaunchConfigurationName]; !ok {
		return launchConfigurationNotFound(g.LaunchConfigurationName)
	}

	return nil
}

func (m *MemoryStorage) checkNewGroupLocked(name string) error {
	if name == "" {
		return required("AutoScalingGroupName")
	}

	if len(name) > maxGroupNameLength || strings.Contains(name, ":") {
		return validationError("AutoScalingGroupName must be at most %d characters without a colon", maxGroupNameLength)
	}

	if _, ok := m.GroupRecords[name]; ok {
		return newError(codeAlreadyExists, "AutoScalingGroup by this name already exists - A group with the name %s already exists", name)
	}

	if len(m.GroupRecords) >= maxGroups {
		return newError(codeLimitExceeded, "You have reached the limit of %d Auto Scaling groups", maxGroups)
	}

	return nil
}

func (m *MemoryStorage) buildGroupLocked(in *NewGroup) (*groupRecord, error) {
	req := in.Request

	if req.MinSize == nil {
		return nil, required("MinSize")
	}

	if req.MaxSize == nil {
		return nil, required("MaxSize")
	}

	name := req.AutoScalingGroupName
	r := &groupRecord{
		Group: Group{
			AutoScalingGroupName: name,
			AutoScalingGroupARN:  m.arn("autoScalingGroup:" + newID() + ":autoScalingGroupName/" + name),
			DefaultCooldown:      defaultCooldown,
			HealthCheckType:      healthCheckEC2,
			TerminationPolicies:  []string{terminationDefault},
			DeletionProtection:   protectNone,
			ServiceLinkedRoleARN: fmt.Sprintf("arn:aws:iam::%s:role/aws-service-role/autoscaling.amazonaws.com/AWSServiceRoleForAutoScaling", service.AccountID()),
			AvailabilityZoneDistribution: &AvailabilityZoneDistribution{
				CapacityDistributionStrategy: distributionBestEffort,
			},
			CreatedTime:     m.now(),
			DesiredCapacity: *req.MinSize,
			TargetGroupARNs: targetGroupsOf(req.TargetGroupARNs, req.TrafficSources),
		},
		Suspended:        map[string]time.Time{},
		Hooks:            map[string]*LifecycleHook{},
		Policies:         map[string]*ScalingPolicy{},
		ScheduledActions: map[string]*ScheduledAction{},
		NextRuns:         map[string]time.Time{},
		SubnetZones:      in.Network.SubnetZones,
	}

	if err := applySettings(&r.Group, &req.GroupSettings, &in.Network); err != nil {
		return nil, err
	}

	if r.Group.VPCZoneIdentifier == "" && len(r.Group.AvailabilityZones) == 0 {
		return nil, validationError("At least one Availability Zone or VPC Subnet is required.")
	}

	for i := range req.Tags {
		tag := req.Tags[i]
		tag.ResourceID = name

		if err := putTag(r, &tag); err != nil {
			return nil, err
		}
	}

	for i := range req.LifecycleHookSpecificationList {
		if err := m.putHookLocked(r, &req.LifecycleHookSpecificationList[i]); err != nil {
			return nil, err
		}
	}

	return r, nil
}

// targetGroupsOf merges the target groups named both ways, without duplicates.
func targetGroupsOf(arns []string, sources []TrafficSource) []string {
	out := []string{}

	for _, arn := range arns {
		if !slices.Contains(out, arn) {
			out = append(out, arn)
		}
	}

	for _, source := range sources {
		if !slices.Contains(out, source.Identifier) {
			out = append(out, source.Identifier)
		}
	}

	return out
}

// applySettings changes g as the settings of a request ask and checks the
// result.
func applySettings(g *Group, s *GroupSettings, network *Network) error {
	if err := checkSettings(s); err != nil {
		return err
	}

	applyOptions(g, s)

	if err := applyLaunchSource(g, s); err != nil {
		return err
	}

	if err := applyNetwork(g, s, network); err != nil {
		return err
	}

	return applySizes(g, s)
}

func checkSettings(s *GroupSettings) error {
	if err := checkSources(s, ""); err != nil {
		return err
	}

	if s.InstanceLifecyclePolicy != nil {
		return validationError("InstanceLifecyclePolicy is not supported by kumo")
	}

	if len(s.AvailabilityZoneIDs) > 0 {
		return validationError("AvailabilityZoneIds is not supported by kumo, use AvailabilityZones")
	}

	if s.DesiredCapacityType != "" && s.DesiredCapacityType != capacityTypeUnits {
		return validationError("DesiredCapacityType %s requires InstanceRequirements, which kumo does not support", s.DesiredCapacityType)
	}

	if s.MaxInstanceLifetime != nil && *s.MaxInstanceLifetime != 0 && *s.MaxInstanceLifetime < minInstanceLifetime {
		return validationError("MaxInstanceLifetime must be 0 or at least %d", minInstanceLifetime)
	}

	if s.DeletionProtection != "" && !slices.Contains([]string{protectNone, protectForceDeletion, protectAllDeletion}, s.DeletionProtection) {
		return validationError("Invalid DeletionProtection: %s", s.DeletionProtection)
	}

	if err := checkHealthCheckType(s.HealthCheckType); err != nil {
		return err
	}

	if err := checkMaintenancePolicy(s.InstanceMaintenancePolicy); err != nil {
		return err
	}

	return checkTerminationPolicies(s.TerminationPolicies)
}

// checkMaintenancePolicy checks that a policy carries both percentages, and
// that they are within their ranges or both clear the policy.
func checkMaintenancePolicy(p *InstanceMaintenancePolicy) error {
	if p == nil {
		return nil
	}

	if p.MinHealthyPercentage == nil || p.MaxHealthyPercentage == nil {
		return validationError("Both MinHealthyPercentage and MaxHealthyPercentage must be specified")
	}

	low, high := *p.MinHealthyPercentage, *p.MaxHealthyPercentage
	if low == clearPercentage && high == clearPercentage {
		return nil
	}

	if low < 0 || low > maxMinHealthy || high < minMaxHealthy || high > maxMaxHealthy || high-low > maxHealthySpread {
		return validationError("MinHealthyPercentage must be 0 to %d and MaxHealthyPercentage %d to %d, at most %d apart, or both %d to clear the policy",
			maxMinHealthy, minMaxHealthy, maxMaxHealthy, maxHealthySpread, clearPercentage)
	}

	return nil
}

func checkHealthCheckType(value string) error {
	if value == "" {
		return nil
	}

	known := []string{healthCheckEC2, healthCheckELB, healthCheckEBS, healthCheckVPCLattice}

	for part := range strings.SplitSeq(value, ",") {
		if !slices.Contains(known, part) {
			return validationError("HealthCheckType must be a comma separated list of %s", strings.Join(known, ", "))
		}
	}

	return nil
}

func checkTerminationPolicies(policies []string) error {
	for _, policy := range policies {
		if !slices.Contains(terminationPolicyTypes(), policy) {
			return validationError("%s: %s is not supported, use one of %s",
				terminationPolicyOption, policy, strings.Join(terminationPolicyTypes(), ", "))
		}
	}

	return nil
}

// assign stores *src in dst when the request carries it.
func assign[T any](dst, src *T) {
	if src != nil {
		*dst = *src
	}
}

// assignSet stores src in dst when it is not the zero value.
func assignSet[T comparable](dst *T, src T) {
	var zero T

	if src != zero {
		*dst = src
	}
}

func applyOptions(g *Group, s *GroupSettings) {
	assignSet(&g.HealthCheckType, s.HealthCheckType)
	assignSet(&g.ServiceLinkedRoleARN, s.ServiceLinkedRoleARN)
	assignSet(&g.DesiredCapacityType, s.DesiredCapacityType)
	assignSet(&g.DeletionProtection, s.DeletionProtection)
	assignSet(&g.CapacityReservationSpecification, s.CapacityReservationSpecification)
	assignSet(&g.AvailabilityZoneDistribution, s.AvailabilityZoneDistribution)
	assign(&g.DefaultCooldown, s.DefaultCooldown)
	assign(&g.HealthCheckGracePeriod, s.HealthCheckGracePeriod)
	assign(&g.PlacementGroup, s.PlacementGroup)
	assign(&g.NewInstancesProtectedFromScaleIn, s.NewInstancesProtectedFromScaleIn)
	assign(&g.CapacityRebalance, s.CapacityRebalance)
	assign(&g.Context, s.Context)

	if len(s.TerminationPolicies) > 0 {
		g.TerminationPolicies = s.TerminationPolicies
	}

	if p := s.InstanceMaintenancePolicy; p != nil {
		g.InstanceMaintenancePolicy = p
		if *p.MinHealthyPercentage == clearPercentage {
			g.InstanceMaintenancePolicy = nil
		}
	}

	if s.MaxInstanceLifetime != nil {
		g.MaxInstanceLifetime = s.MaxInstanceLifetime
		if *s.MaxInstanceLifetime == 0 {
			g.MaxInstanceLifetime = nil
		}
	}

	if s.DefaultInstanceWarmup != nil {
		g.DefaultInstanceWarmup = s.DefaultInstanceWarmup
		if *s.DefaultInstanceWarmup < 0 {
			g.DefaultInstanceWarmup = nil
		}
	}
}

// applyNetwork sets the subnets and zones of g. With subnets the zones are the
// ones of the subnets, and zones named along must cover them.
func applyNetwork(g *Group, s *GroupSettings, network *Network) error {
	for _, zone := range s.AvailabilityZones {
		if !slices.Contains(network.Zones, zone) {
			return validationError("Invalid Availability Zone: %s", zone)
		}
	}

	assign(&g.VPCZoneIdentifier, s.VPCZoneIdentifier)

	if g.VPCZoneIdentifier == "" {
		if len(s.AvailabilityZones) > 0 {
			g.AvailabilityZones = s.AvailabilityZones
		}

		return nil
	}

	if s.VPCZoneIdentifier == nil && len(s.AvailabilityZones) == 0 {
		return nil
	}

	zones := []string{}

	for _, subnet := range subnetsOf(g) {
		zone := network.SubnetZones[subnet]
		if len(s.AvailabilityZones) > 0 && !slices.Contains(s.AvailabilityZones, zone) {
			return validationError("The availability zone of subnet %s is not among the AvailabilityZones of the request", subnet)
		}

		if !slices.Contains(zones, zone) {
			zones = append(zones, zone)
		}
	}

	slices.Sort(zones)
	g.AvailabilityZones = zones

	return nil
}

// subnetsOf returns the subnets of a group.
func subnetsOf(g *Group) []string {
	if g.VPCZoneIdentifier == "" {
		return nil
	}

	parts := strings.Split(g.VPCZoneIdentifier, ",")
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
	}

	return parts
}

// applySizes sets the sizes of g. A desired capacity the request leaves out
// follows the new bounds.
func applySizes(g *Group, s *GroupSettings) error {
	assign(&g.MinSize, s.MinSize)
	assign(&g.MaxSize, s.MaxSize)

	if g.MinSize < 0 || g.MaxSize < g.MinSize {
		return validationError("Max bound, %d, must be greater than or equal to min bound, %d", g.MaxSize, g.MinSize)
	}

	if s.DesiredCapacity == nil {
		g.DesiredCapacity = min(max(g.DesiredCapacity, g.MinSize), g.MaxSize)

		return nil
	}

	g.DesiredCapacity = *s.DesiredCapacity

	return checkDesired(g, g.DesiredCapacity)
}

func checkDesired(g *Group, desired int) error {
	if desired < g.MinSize || desired > g.MaxSize {
		return validationError("Desired capacity:%d must be between the specified min size:%d and max size:%d", desired, g.MinSize, g.MaxSize)
	}

	return nil
}

// UpdateGroup changes the settings of a group.
func (m *MemoryStorage) UpdateGroup(_ context.Context, name string, change *GroupChange) error {
	return m.withGroup(name, func(r *groupRecord) error {
		if err := checkNotRefreshing(r, change.Settings); err != nil {
			return err
		}

		updated := clone(&r.Group)
		if err := applySettings(updated, change.Settings, &change.Network); err != nil {
			return err
		}

		if err := m.checkLaunchSourceLocked(updated); err != nil {
			return err
		}

		if r.WarmPool != nil && !r.WarmPoolDeleting {
			if err := checkWarmPoolPolicy(updated); err != nil {
				return err
			}
		}

		if updated.DesiredCapacity != r.Group.DesiredCapacity {
			r.Cause = fmt.Sprintf("At %s a user request update of AutoScalingGroup constraints changing the desired capacity from %d to %d.",
				m.now().Format(time.RFC3339), r.Group.DesiredCapacity, updated.DesiredCapacity)
		}

		r.Group = *updated

		if change.Settings.VPCZoneIdentifier != nil {
			r.SubnetZones = change.Network.SubnetZones
		}

		return nil
	})
}

// checkNotRefreshing fails a change of what a group launches from while a
// refresh with a desired configuration is under way.
func checkNotRefreshing(r *groupRecord, s *GroupSettings) error {
	refresh := r.activeRefresh()
	if refresh == nil || refresh.Target == nil || (s.LaunchConfigurationName == "" && s.LaunchTemplate == nil && s.MixedInstancesPolicy == nil) {
		return nil
	}

	return validationError("An active instance refresh with a desired configuration exists. All configuration options derived from " +
		"the desired configuration are not available for update while the instance refresh is active.")
}

// SetDesiredCapacity changes the desired capacity of a group.
func (m *MemoryStorage) SetDesiredCapacity(_ context.Context, name string, desired int, honorCooldown bool) error {
	return m.withGroup(name, func(r *groupRecord) error {
		if err := checkDesired(&r.Group, desired); err != nil {
			return err
		}

		if honorCooldown && m.now().Before(r.CooldownUntil) {
			return cooldownError(r)
		}

		m.setDesiredLocked(r, desired, r.Group.DefaultCooldown,
			fmt.Sprintf("a user request explicitly set group desired capacity changing the desired capacity from %d to %d",
				r.Group.DesiredCapacity, desired))

		return nil
	})
}

func (m *MemoryStorage) setDesiredLocked(r *groupRecord, desired, cooldown int, cause string) {
	if desired == r.Group.DesiredCapacity {
		return
	}

	r.Group.DesiredCapacity = desired
	r.Cause = fmt.Sprintf("At %s %s.", m.now().Format(time.RFC3339), cause)
	r.CooldownUntil = m.now().Add(time.Duration(cooldown) * time.Second)
}

func cooldownError(r *groupRecord) *Error {
	return newError(codeScalingActivityInProgress, "Scaling activity of group %s is in its cooldown until %s",
		r.Group.AutoScalingGroupName, r.CooldownUntil.Format(time.RFC3339))
}

// DeleteGroup deletes a group. Without force the group must have no instances;
// with it the returned instances are left to terminate.
func (m *MemoryStorage) DeleteGroup(_ context.Context, name string, force bool) (*DeletedGroup, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	r, ok := m.GroupRecords[name]
	if !ok {
		return nil, groupNotFound(name)
	}

	protection := r.Group.DeletionProtection
	if protection == protectAllDeletion || (force && protection == protectForceDeletion) {
		return nil, validationError("AutoScalingGroup %s has deletion protection %s", name, protection)
	}

	if !force && len(r.Instances) > 0 {
		return nil, newError(codeResourceInUse, "You cannot delete an AutoScalingGroup while there are instances or pending Spot instance request(s) still in the group.")
	}

	deleted := &DeletedGroup{TargetGroupARNs: r.Group.TargetGroupARNs}

	for _, inst := range slices.Clone(r.Instances) {
		if inst.ID != "" {
			deleted.InstanceIDs = append(deleted.InstanceIDs, inst.ID)
			m.finishTerminationLocked(r, inst, m.becausef("a user request deleted the AutoScalingGroup"))
		}
	}

	m.closeActivitiesLocked(name)
	delete(m.GroupRecords, name)
	m.saveLocked()

	return deleted, nil
}
