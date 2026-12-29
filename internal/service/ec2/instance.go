package ec2

import (
	"context"
	"crypto/rand"
	"fmt"
)

// TerminateInstances terminates EC2 instances. Terminating a terminated
// instance succeeds and changes nothing. Termination or stop protection fails
// the request, but as AWS documents for termination protection, only the
// instances in the availability zones of the protected ones are spared; those
// in other zones are still terminated.
func (m *MemoryStorage) TerminateInstances(_ context.Context, instanceIDs []string) ([]InstanceStateChange, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	instances, err := m.instancesLocked(instanceIDs)
	if err != nil {
		return nil, err
	}

	refused := m.checkTerminableLocked(instanceIDs)
	protectedZones := m.protectedZonesLocked(instances)

	var changes []InstanceStateChange

	for _, inst := range instances {
		if !protectedZones[m.instanceZoneLocked(inst)] {
			changes = append(changes, m.terminateLocked(inst))
		}
	}

	m.saveLocked()

	if refused != nil {
		return nil, refused
	}

	return changes, nil
}

// DescribeInstances describes EC2 instances.
func (m *MemoryStorage) DescribeInstances(_ context.Context, instanceIDs []string) ([]*Reservation, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	if len(instanceIDs) == 0 {
		reservations := make([]*Reservation, 0, len(m.Reservations))

		for _, r := range m.Reservations {
			view := r.clone()
			for i, inst := range view.Instances {
				view.Instances[i] = m.instanceViewLocked(inst)
				view.Instances[i].LaunchIndex = i
			}

			reservations = append(reservations, view)
		}

		return reservations, nil
	}

	if err := m.checkInstancesExistLocked(instanceIDs); err != nil {
		return nil, err
	}

	reservationMap := make(map[string]*Reservation)

	for _, id := range instanceIDs {
		instance := m.Instances[id]

		for resID, res := range m.Reservations {
			for i, inst := range res.Instances {
				if inst.InstanceID == id {
					if _, ok := reservationMap[resID]; !ok {
						reservationMap[resID] = &Reservation{
							ReservationID: res.ReservationID,
							OwnerID:       res.OwnerID,
							Instances:     []*Instance{},
						}
					}

					view := m.instanceViewLocked(instance)
					view.LaunchIndex = i
					reservationMap[resID].Instances = append(reservationMap[resID].Instances, view)
				}
			}
		}
	}

	reservations := make([]*Reservation, 0, len(reservationMap))
	for _, r := range reservationMap {
		reservations = append(reservations, r)
	}

	return reservations, nil
}

// StartInstances starts stopped EC2 instances, assigning a new public IPv4
// address to those configured to receive one. Starting a running instance
// changes nothing; a stopping or terminated one is refused.
func (m *MemoryStorage) StartInstances(_ context.Context, instanceIDs []string) ([]InstanceStateChange, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	instances, err := m.instancesLocked(instanceIDs)
	if err != nil {
		return nil, err
	}

	if err := requireStates(instances, "started",
		InstanceStatePending, InstanceStateRunning, InstanceStateStopped); err != nil {
		return nil, err
	}

	var changes []InstanceStateChange

	for _, inst := range instances {
		change := changeState(inst,
			InstanceState{Code: InstanceStatePending, Name: InstanceStateNamePending},
			InstanceState{Code: InstanceStateRunning, Name: InstanceStateNameRunning})
		if change.PreviousState.Code == InstanceStateStopped {
			m.renewAutoPublicIPLocked(inst)
		}

		changes = append(changes, change)
	}

	m.saveLocked()

	return changes, nil
}

// StopInstances stops running EC2 instances, releasing the public IPv4
// addresses EC2 assigned them. Stopping a stopped instance changes nothing; a
// terminated one is refused.
func (m *MemoryStorage) StopInstances(_ context.Context, instanceIDs []string) ([]InstanceStateChange, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	instances, err := m.instancesLocked(instanceIDs)
	if err != nil {
		return nil, err
	}

	if err := requireStates(instances, "stopped",
		InstanceStatePending, InstanceStateRunning, InstanceStateStopping, InstanceStateStopped); err != nil {
		return nil, err
	}

	if err := m.checkNotProtectedLocked(instanceIDs, func(i *Instance) bool { return i.DisableAPIStop },
		"stopped", attrDisableAPIStop); err != nil {
		return nil, err
	}

	var changes []InstanceStateChange

	for _, inst := range instances {
		change := changeState(inst,
			InstanceState{Code: InstanceStateStopping, Name: InstanceStateNameStopping},
			InstanceState{Code: InstanceStateStopped, Name: InstanceStateNameStopped})
		if change.PreviousState != change.CurrentState {
			m.releaseAutoPublicIPLocked(inst)
		}

		changes = append(changes, change)
	}

	m.saveLocked()

	return changes, nil
}

// generatePrivateIP generates a random private IP address.
func generatePrivateIP() string {
	return fmt.Sprintf("10.0.%d.%d", randByte(), randByte())
}

// randByte returns a random byte value.
func randByte() int {
	b := make([]byte, 1)
	_, _ = rand.Read(b)

	return int(b[0])
}
