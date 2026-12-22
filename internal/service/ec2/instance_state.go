package ec2

import "slices"

// instancesLocked returns the instances the IDs name, in request order. An ID
// that names no instance fails the whole call, so that a request never applies
// to only some of its instances. The caller must hold the lock.
func (m *MemoryStorage) instancesLocked(ids []string) ([]*Instance, error) {
	instances := make([]*Instance, 0, len(ids))

	for _, id := range ids {
		inst, ok := m.Instances[id]
		if !ok {
			return nil, instanceNotFound(id)
		}

		instances = append(instances, inst)
	}

	return instances, nil
}

// requireStates refuses the action unless every instance is in one of the states.
func requireStates(instances []*Instance, action string, states ...int) error {
	for _, inst := range instances {
		if !slices.Contains(states, inst.State.Code) {
			return instanceStateError(inst.InstanceID, action)
		}
	}

	return nil
}

// changeState moves the instance to the settled state and returns the change
// AWS reports, whose current state is the transitional one. kumo completes a
// transition at once, so the instance reads as settled right after the call. An
// instance already in, or on the way to, the settled state does not move.
func changeState(inst *Instance, transitional, settled InstanceState) InstanceStateChange {
	change := InstanceStateChange{InstanceID: inst.InstanceID, PreviousState: inst.State, CurrentState: inst.State}

	if inst.State != transitional && inst.State != settled {
		inst.State = settled
		change.CurrentState = transitional
	}

	return change
}

// protectedZonesLocked returns the availability zones that hold an instance
// with termination protection. The caller must hold the lock.
func (m *MemoryStorage) protectedZonesLocked(instances []*Instance) map[string]bool {
	zones := make(map[string]bool)

	for _, inst := range instances {
		if inst.DisableAPITermination {
			zones[m.instanceZoneLocked(inst)] = true
		}
	}

	return zones
}

// terminateLocked terminates the instance and releases its addresses and the
// volumes that are deleted with it. The caller must hold the lock.
func (m *MemoryStorage) terminateLocked(inst *Instance) InstanceStateChange {
	change := changeState(inst,
		InstanceState{Code: InstanceStateShuttingDown, Name: InstanceStateNameShuttingDown},
		InstanceState{Code: InstanceStateTerminated, Name: InstanceStateNameTerminated})

	if change.PreviousState.Code != InstanceStateTerminated {
		m.releaseInstanceAddressLocked(inst)
	}

	m.releaseInstanceAddressesLocked(inst.InstanceID)
	m.deleteInstanceVolumesLocked(inst.InstanceID, false)

	return change
}
