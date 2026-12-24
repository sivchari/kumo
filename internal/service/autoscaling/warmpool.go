package autoscaling

import (
	"context"
	"slices"
)

const (
	poolHibernated        = "Hibernated"
	unlimitedPrepared     = -1
	noWarmPoolMessageBase = "No warm pool found for Auto Scaling group "
)

// PutWarmPool creates or updates the warm pool of a group. Members the request
// leaves out keep their value.
func (m *MemoryStorage) PutWarmPool(_ context.Context, req *PutWarmPoolRequest) error {
	if req.PoolState == poolHibernated {
		return validationError("PoolState %s is not supported: kumo's EC2 cannot hibernate instances", poolHibernated)
	}

	if req.PoolState != "" && req.PoolState != poolStopped && req.PoolState != poolRunning {
		return validationError("PoolState must be %s or %s", poolStopped, poolRunning)
	}

	if req.MinSize != nil && *req.MinSize < 0 {
		return validationError("MinSize must not be negative")
	}

	if req.MaxGroupPreparedCapacity != nil && *req.MaxGroupPreparedCapacity < unlimitedPrepared {
		return validationError("MaxGroupPreparedCapacity must be at least %d", unlimitedPrepared)
	}

	return m.withGroup(req.AutoScalingGroupName, func(r *groupRecord) error {
		if usesSpot(&r.Group) {
			return warmPoolSpotError()
		}

		pool := &WarmPool{PoolState: poolStopped}
		if r.WarmPool != nil {
			pool = clone(r.WarmPool)
		}

		assignSet(&pool.PoolState, req.PoolState)
		assignSet(&pool.InstanceReusePolicy, req.InstanceReusePolicy)
		assign(&pool.MinSize, req.MinSize)

		if limit := req.MaxGroupPreparedCapacity; limit != nil {
			pool.MaxGroupPreparedCapacity = limit
			if *limit == unlimitedPrepared {
				pool.MaxGroupPreparedCapacity = nil
			}
		}

		r.WarmPool, r.WarmPoolDeleting = pool, false

		return nil
	})
}

func warmPoolSpotError() *Error {
	return validationError("Warm pools don't support Spot Instances within mixed instance groups. The mixed instances policy must be configured for On-Demand Instances only.")
}

// DeleteWarmPool deletes the warm pool of a group. Without force its instances
// leave through their lifecycle hooks; with it they are returned to terminate
// at once.
func (m *MemoryStorage) DeleteWarmPool(_ context.Context, group string, force bool) (*DeletedGroup, error) {
	deleted := &DeletedGroup{}

	err := m.withGroup(group, func(r *groupRecord) error {
		if r.WarmPool == nil {
			return validationError("%s%s", noWarmPoolMessageBase, group)
		}

		cause := m.becausef("a user request deleted the warm pool")

		for _, inst := range slices.Clone(r.Instances) {
			m.dropWarmLocked(r, inst, force, deleted, cause)
		}

		r.WarmPoolDeleting = true
		if r.count(func(i *instance) bool { return i.Warm }) == 0 {
			r.WarmPool, r.WarmPoolDeleting = nil, false
		}

		return nil
	})

	return deleted, err
}

func (m *MemoryStorage) dropWarmLocked(r *groupRecord, inst *instance, force bool, deleted *DeletedGroup, cause string) {
	switch {
	case !inst.Warm:
	case inst.ID == "":
		// The launch in progress reports back to nothing and is terminated.
		m.endActivityLocked(r, inst, activityCancelled, "")
		r.remove(inst)
	case force:
		deleted.InstanceIDs = append(deleted.InstanceIDs, inst.ID)
		m.finishTerminationLocked(r, inst, cause)
	case !inst.leaving():
		m.beginTerminationLocked(r, inst, cause)
	}
}
