package autoscaling

import (
	"context"
	"slices"
	"time"
)

// maxInstancesPerCall is how many instances one request may name.
const maxInstancesPerCall = 20

func instanceNotInGroup(id, group string) *Error {
	return validationError("The instance %s is not part of Auto Scaling group %s.", id, group)
}

func instanceNotManaged(id string) *Error {
	return validationError("Instance Id not found - No managed instance found for instance ID: %s", id)
}

func instanceInWarmPool(id string) *Error {
	return validationError("This operation cannot be performed on instance %s, which is in a warm pool.", id)
}

// AttachInstances adds running instances to a group and raises its desired
// capacity by as many.
func (m *MemoryStorage) AttachInstances(_ context.Context, name string, instances []*ComputeInstance) error {
	return m.withGroup(name, func(r *groupRecord) error {
		if r.suspended(processLaunch) {
			return validationError("Instances cannot be attached to Auto Scaling group %s while its Launch process is suspended.", name)
		}

		if err := m.checkAttachableLocked(r, instances); err != nil {
			return err
		}

		desired := r.Group.DesiredCapacity + len(instances)
		cause := m.becausef("a user request attached %d instances, increasing the desired capacity from %d to %d",
			len(instances), r.Group.DesiredCapacity, desired)

		r.Group.DesiredCapacity = desired

		for _, attached := range instances {
			m.LastKey++
			inst := &instance{
				Key:              m.LastKey,
				ID:               attached.ID,
				AvailabilityZone: attached.AvailabilityZone,
				SubnetID:         attached.SubnetID,
				InstanceType:     attached.InstanceType,
				Spot:             attached.Spot,
				HealthStatus:     healthHealthy,
				Protected:        r.Group.NewInstancesProtectedFromScaleIn,
				LaunchedAt:       m.now(),
			}
			r.Instances = append(r.Instances, inst)
			m.startActivityLocked(r, inst, describeAttach, cause)
			m.enterLocked(r, inst, transitionLaunching)
		}

		return nil
	})
}

func (m *MemoryStorage) checkAttachableLocked(r *groupRecord, instances []*ComputeInstance) error {
	if len(instances) > maxInstancesPerCall {
		return validationError("You can attach at most %d instances at a time", maxInstancesPerCall)
	}

	for _, inst := range instances {
		if inst.State != ec2Running {
			return validationError("Instance %s is not in correct state.", inst.ID)
		}

		if _, found := m.findInstanceLocked(inst.ID); found != nil {
			return validationError("Instance %s is already part of an Auto Scaling group.", inst.ID)
		}

		if !slices.Contains(r.Group.AvailabilityZones, inst.AvailabilityZone) {
			return validationError("Instance %s is not in an Availability Zone of the Auto Scaling group.", inst.ID)
		}
	}

	if desired := r.Group.DesiredCapacity + len(instances); desired > r.Group.MaxSize {
		return validationError("Attaching %d instances would raise the desired capacity to %d, above the max size %d.",
			len(instances), desired, r.Group.MaxSize)
	}

	return nil
}

// membersLocked returns the instances of the group the IDs name. One of them
// being unknown or on its way out fails the whole call.
func membersLocked(r *groupRecord, ids []string) ([]*instance, error) {
	members := make([]*instance, 0, len(ids))

	for _, id := range ids {
		inst := r.instance(id)
		if inst == nil || inst.leaving() {
			return nil, instanceNotInGroup(id, r.Group.AutoScalingGroupName)
		}

		members = append(members, inst)
	}

	return members, nil
}

// DetachInstances takes instances in service out of a group without
// terminating them, and returns the activities doing so.
func (m *MemoryStorage) DetachInstances(_ context.Context, name string, ids []string, decrement bool) ([]*Activity, error) {
	activities := []*Activity{}

	err := m.withGroup(name, func(r *groupRecord) error {
		members, err := membersLocked(r, ids)
		if err != nil {
			return err
		}

		if err := checkDetachable(r, members, decrement); err != nil {
			return err
		}

		if decrement {
			r.Group.DesiredCapacity -= len(members)
		}

		for _, inst := range members {
			inst.Actions = nil
			inst.setPhase(phaseDetaching)
			cause := m.becausef("instance %s was detached in response to a user request", inst.ID)
			activities = append(activities, clone(m.startActivityLocked(r, inst, describeDetach, cause)))
		}

		return nil
	})

	return activities, err
}

func checkDetachable(r *groupRecord, members []*instance, decrement bool) error {
	if len(members) > maxInstancesPerCall {
		return validationError("You can detach at most %d instances at a time", maxInstancesPerCall)
	}

	for _, inst := range members {
		if inst.lifecycleState() != phaseInService {
			return validationError("Instance %s is not in InService state.", inst.ID)
		}
	}

	if decrement && r.Group.DesiredCapacity-len(members) < r.Group.MinSize {
		return validationError("Detaching %d instances would lower the desired capacity below the min size %d.",
			len(members), r.Group.MinSize)
	}

	return nil
}

// TerminateInstance terminates one instance of a group.
func (m *MemoryStorage) TerminateInstance(_ context.Context, id string, decrement bool) (*Activity, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	r, inst := m.findInstanceLocked(id)
	if inst == nil {
		return nil, instanceNotManaged(id)
	}

	if inst.leaving() {
		return nil, newError(codeScalingActivityInProgress, "Instance %s is already leaving the group", id)
	}

	if inst.Warm {
		return nil, instanceInWarmPool(id)
	}

	if decrement && r.Group.DesiredCapacity <= r.Group.MinSize {
		return nil, validationError("Currently, desiredSize equals minSize (%d). Terminating instance without replacement will violate group's min size constraint. Either set shouldDecrementDesiredCapacity flag to false or lower group's min size.", r.Group.MinSize)
	}

	if decrement {
		r.Group.DesiredCapacity--
	}

	activity := m.beginTerminationLocked(r, inst, m.becausef("instance %s was taken out of service in response to a user request", id))
	m.saveLocked()

	return clone(activity), nil
}

// SetInstanceProtection sets whether instances are protected from scale in.
func (m *MemoryStorage) SetInstanceProtection(_ context.Context, name string, ids []string, protected bool) error {
	return m.withGroup(name, func(r *groupRecord) error {
		members, err := membersLocked(r, ids)
		if err != nil {
			return err
		}

		if i := slices.IndexFunc(members, func(inst *instance) bool { return inst.Warm }); i >= 0 {
			return instanceInWarmPool(members[i].ID)
		}

		for _, inst := range members {
			inst.Protected = protected
		}

		return nil
	})
}

// SetInstanceHealth sets the health status of an instance. With respectGrace,
// marking it unhealthy does nothing during the health check grace period.
func (m *MemoryStorage) SetInstanceHealth(_ context.Context, id, status string, respectGrace bool) error {
	if status != healthHealthy && status != healthUnhealthy {
		return validationError("Valid instance health states are: [%s, %s].", healthHealthy, healthUnhealthy)
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	r, inst := m.findInstanceLocked(id)
	if inst == nil {
		return instanceNotManaged(id)
	}

	grace := time.Duration(r.Group.HealthCheckGracePeriod) * time.Second
	inGrace := inst.InServiceAt.IsZero() || m.now().Before(inst.InServiceAt.Add(grace))

	if inst.leaving() || (status == healthUnhealthy && respectGrace && grace > 0 && inGrace) {
		return nil
	}

	inst.HealthStatus = status

	if status == healthUnhealthy {
		inst.UnhealthyCause = m.becausef("an instance was taken out of service in response to a user health-check")
	}

	m.saveLocked()

	return nil
}
