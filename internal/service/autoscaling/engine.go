package autoscaling

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
)

// maxSteps bounds the steps one reconcile runs.
const maxSteps = 1000

// reconcile brings a group to what was asked of it, running the steps its
// storage returns outside the storage lock. There is no background loop: every
// request that changes or reads groups reconciles first, which shows the same
// state a loop would.
func (s *Service) reconcile(ctx context.Context, group string) {
	// A client that goes away must not leave a step half done.
	ctx = context.WithoutCancel(ctx)

	s.observe(ctx, group)

	for range maxSteps {
		step := s.storage.NextStep(ctx, group)
		if step == nil {
			break
		}

		if orphan := s.storage.FinishStep(ctx, step, s.execute(ctx, step)); orphan != "" {
			s.terminate(ctx, orphan)
		}
	}

	s.send(ctx)
}

// reconcileAll reconciles the named groups, or every group.
func (s *Service) reconcileAll(ctx context.Context, names ...string) {
	groups, err := s.storage.Groups(ctx, names)
	if err != nil {
		return
	}

	for _, group := range groups {
		s.reconcile(ctx, group.AutoScalingGroupName)
	}
}

// InstancesChanged reconciles the groups of instances whose state changed in
// EC2, so that EC2 shows their replacements at once.
func (s *Service) InstancesChanged(ctx context.Context, ids []string) {
	done := map[string]bool{}

	for _, id := range ids {
		if group := s.storage.GroupOf(ctx, id); group != "" && !done[group] {
			done[group] = true

			s.reconcile(ctx, group)
		}
	}
}

// observe reports to the storage what EC2 says about the instances of a group.
func (s *Service) observe(ctx context.Context, group string) {
	observed := s.storage.Observations(ctx, group)
	if len(observed) == 0 {
		return
	}

	ids := make([]string, len(observed))
	for i := range observed {
		ids[i] = observed[i].InstanceID
	}

	instances := s.compute.Instances(ctx, ids)

	for i := range observed {
		if inst, ok := instances[observed[i].InstanceID]; ok {
			observed[i].State = inst.State
		}
	}

	s.storage.ReportStates(ctx, group, observed)
}

func (s *Service) execute(ctx context.Context, step *Step) *StepResult {
	result := &StepResult{}

	switch step.Kind {
	case StepLaunch:
		result.Instance, result.Err = s.launch(ctx, step.Launch)
	case StepStart:
		result.Err = s.compute.StartInstance(ctx, step.InstanceID)
	case StepStop:
		result.Err = s.compute.StopInstance(ctx, step.InstanceID)
	case StepTerminate:
		result.Err = s.compute.TerminateInstance(ctx, step.InstanceID)
	case StepRegister:
		s.register(ctx, step.Group, step.TargetGroupARNs, []string{step.InstanceID})
	case StepDeregister:
		s.deregister(ctx, step.TargetGroupARNs, []string{step.InstanceID})
	case StepDetach:
		s.deregister(ctx, step.TargetGroupARNs, []string{step.InstanceID})
		result.Err = s.compute.UntagInstances(ctx, []string{step.InstanceID}, []string{groupNameTag})
	}

	if result.Err != nil {
		slog.WarnContext(ctx, "autoscaling step failed", "group", step.Group, "instance", step.InstanceID, "error", result.Err)
	}

	return result
}

// launch tries the placements in order until one succeeds.
func (s *Service) launch(ctx context.Context, spec *LaunchSpec) (*ComputeInstance, error) {
	err := errors.New("autoscaling: no subnet or availability zone to launch in")

	for _, placement := range spec.Placements {
		var instance *ComputeInstance

		instance, err = s.launchAt(ctx, spec, placement)
		if err == nil {
			return instance, nil
		}
	}

	// The activity reports the message of EC2 as it is.
	return nil, fmt.Errorf("%w", err)
}

// launchAt launches in one placement, trying the instance types of the spec in
// order.
func (s *Service) launchAt(ctx context.Context, spec *LaunchSpec, at Placement) (*ComputeInstance, error) {
	if spec.Template == nil {
		instance, err := s.compute.LaunchInstance(ctx, spec.LaunchConfiguration, at, spec.Tags)
		if err != nil {
			return nil, fmt.Errorf("%w", err)
		}

		return instance, nil
	}

	types := spec.InstanceTypes
	if len(types) == 0 {
		types = []string{""}
	}

	var err error

	for _, instanceType := range types {
		launch := *spec.Template
		launch.InstanceType = instanceType

		var instance *ComputeInstance

		instance, err = s.compute.LaunchFromTemplate(ctx, &launch, at, spec.Tags)
		if err == nil {
			return instance, nil
		}
	}

	return nil, fmt.Errorf("%w", err)
}

func (s *Service) terminate(ctx context.Context, ids ...string) {
	for _, id := range ids {
		if err := s.compute.TerminateInstance(ctx, id); err != nil {
			slog.WarnContext(ctx, "autoscaling could not terminate an instance", "instance", id, "error", err)
		}
	}
}

// register registers instances of the group with target groups, then takes
// back what a concurrent request made stale: a target group detached, or an
// instance on its way out, while the registration ran. A request that comes
// later deregisters by itself.
func (s *Service) register(ctx context.Context, group string, targetGroups, ids []string) {
	for _, arn := range targetGroups {
		for _, id := range ids {
			if err := s.loadBalancing.RegisterInstance(ctx, arn, id); err != nil {
				slog.WarnContext(ctx, "autoscaling could not register a target", "targetGroup", arn, "error", err)
			}
		}
	}

	view, err := s.storage.Group(ctx, group)
	if err != nil {
		// The group is gone.
		s.deregister(ctx, targetGroups, ids)

		return
	}

	detached := slices.DeleteFunc(slices.Clone(targetGroups), func(arn string) bool {
		return slices.Contains(view.TargetGroupARNs, arn)
	})
	left := slices.DeleteFunc(slices.Clone(ids), func(id string) bool { return staying(view, id) })

	s.deregister(ctx, detached, ids)
	s.deregister(ctx, targetGroups, left)
}

// staying reports whether the instance is in the group and not on its way out.
func staying(view *GroupView, id string) bool {
	return slices.ContainsFunc(view.Instances, func(i GroupInstance) bool {
		return i.InstanceID == id && i.LifecycleState != phaseDetaching && !strings.HasPrefix(i.LifecycleState, phaseTerminating)
	})
}

func (s *Service) deregister(ctx context.Context, targetGroups, ids []string) {
	for _, arn := range targetGroups {
		for _, id := range ids {
			// The target group may be gone already, and then so is the target.
			if err := s.loadBalancing.DeregisterInstance(ctx, arn, id); err != nil {
				slog.DebugContext(ctx, "autoscaling could not deregister a target", "targetGroup", arn, "error", err)
			}
		}
	}
}

// send delivers the queued notifications.
func (s *Service) send(ctx context.Context) {
	for _, message := range s.storage.TakeMessages(ctx) {
		if err := s.notifier.Notify(ctx, message.TargetARN, message.Subject, message.Body); err != nil {
			slog.WarnContext(ctx, "autoscaling could not send a notification", "target", message.TargetARN, "error", err)
		}
	}
}
