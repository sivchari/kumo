package ec2

import "slices"

// instancesLocked returns the instances the IDs name, in request order. A
// malformed ID, or one that names no instance, fails the whole call, so that a
// request never applies to only some of its instances. The caller must hold the
// lock.
func (m *MemoryStorage) instancesLocked(ids []string) ([]*Instance, error) {
	// A malformed ID is reported ahead of a missing instance.
	for _, id := range ids {
		if err := checkInstanceID(id); err != nil {
			return nil, err
		}
	}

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

// releaseAutoPublicIPLocked gives up the public IPv4 address EC2 assigned to
// the instance, as stopping it does. An Elastic IP address stays. The caller
// must hold the lock.
func (m *MemoryStorage) releaseAutoPublicIPLocked(inst *Instance) {
	if inst.PublicIPAddress == "" || m.holdsElasticIPLocked(inst.InstanceID) {
		return
	}

	// An instance stored before kumo tracked the setting shows it only by the
	// address it holds.
	inst.AutoAssignPublicIP = true
	inst.PublicIPAddress = ""
}

// releaseStaleAddressesLocked gives up the public IPv4 addresses that state
// persisted by older versions left on stopped and terminated instances. An
// Elastic IP address stays on a stopped one. The caller must hold the lock.
func (m *MemoryStorage) releaseStaleAddressesLocked() {
	for _, inst := range m.Instances {
		switch inst.State.Code {
		case InstanceStateStopped:
			m.releaseAutoPublicIPLocked(inst)
		case InstanceStateTerminated:
			inst.PublicIPAddress = ""
		}
	}
}

// renewAutoPublicIPLocked assigns the instance a new public IPv4 address if EC2
// assigns it one and no Elastic IP address takes its place. The caller must
// hold the lock.
func (m *MemoryStorage) renewAutoPublicIPLocked(inst *Instance) {
	if inst.AutoAssignPublicIP && !m.holdsElasticIPLocked(inst.InstanceID) {
		inst.PublicIPAddress = m.newPublicIPLocked()
	}
}

// holdsElasticIPLocked reports whether an Elastic IP address is associated with
// the instance. The caller must hold the lock.
func (m *MemoryStorage) holdsElasticIPLocked(instanceID string) bool {
	for _, a := range m.Addresses {
		if a.InstanceID == instanceID {
			return true
		}
	}

	return false
}

// checkTerminableLocked refuses a termination that names an instance with
// termination or stop protection. The error names the termination protection
// when the request hits both. The caller must hold the lock.
func (m *MemoryStorage) checkTerminableLocked(instanceIDs []string) error {
	if err := m.checkNotProtectedLocked(instanceIDs, func(i *Instance) bool { return guards(i, i.DisableAPITermination) },
		"terminated", attrDisableAPITermination); err != nil {
		return err
	}

	return m.checkNotProtectedLocked(instanceIDs, func(i *Instance) bool { return guards(i, i.DisableAPIStop) },
		"terminated", attrDisableAPIStop)
}

// guards reports whether a protection attribute of the instance still refuses
// its termination. It does not once the instance is terminated, so that
// terminating it again succeeds: state persisted by older versions can hold a
// terminated instance with a protection that nothing can clear.
func guards(inst *Instance, protection bool) bool {
	return protection && inst.State.Code != InstanceStateTerminated
}

// protectedZonesLocked returns the availability zones that hold an instance
// with termination or stop protection. The caller must hold the lock.
func (m *MemoryStorage) protectedZonesLocked(instances []*Instance) map[string]bool {
	zones := make(map[string]bool)

	for _, inst := range instances {
		if guards(inst, inst.DisableAPITermination || inst.DisableAPIStop) {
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
	// No public address is left, whether EC2 assigned it or it was Elastic.
	inst.PublicIPAddress = ""
	m.deleteInstanceVolumesLocked(inst.InstanceID, false)

	return change
}
