package autoscaling

import (
	"context"
	"slices"
	"strings"
	"time"
)

// Statuses of an instance refresh.
const (
	refreshPending            = "Pending"
	refreshInProgress         = "InProgress"
	refreshSuccessful         = "Successful"
	refreshFailed             = "Failed"
	refreshCancelling         = "Cancelling"
	refreshCancelled          = "Cancelled"
	refreshRollbackInProgress = "RollbackInProgress"
	refreshRollbackSuccessful = "RollbackSuccessful"
	refreshRollbackFailed     = "RollbackFailed"
)

// What an instance refresh does with instances protected from scale in, and
// with instances in Standby.
const (
	choiceRefresh   = "Refresh"
	choiceIgnore    = "Ignore"
	choiceWait      = "Wait"
	choiceTerminate = "Terminate"
)

const (
	strategyRolling = "Rolling"
	versionLatest   = "$Latest"
	versionDefault  = "$Default"
	// parameterImagePrefix is what the ImageId of a launch template begins
	// with if a Systems Manager parameter holds the image.
	parameterImagePrefix    = "resolve:ssm:"
	defaultMinHealthy       = 90
	refreshHistory          = 6 * 7 * 24 * time.Hour
	defaultRefreshesPage    = 50
	maxRefreshesPage        = 100
	codeRefreshInProgress   = "InstanceRefreshInProgress"
	codeNoActiveRefresh     = "ActiveInstanceRefreshNotFound"
	codeIrreversibleRefresh = "IrreversibleInstanceRefresh"
)

// RefreshPreferences are the preferences of an instance refresh. kumo refuses
// checkpoints, a bake time and alarms.
type RefreshPreferences struct {
	MinHealthyPercentage      *int   `xml:"MinHealthyPercentage,omitempty"`
	MaxHealthyPercentage      *int   `xml:"MaxHealthyPercentage,omitempty"`
	InstanceWarmup            *int   `xml:"InstanceWarmup,omitempty"`
	SkipMatching              *bool  `xml:"SkipMatching,omitempty"`
	AutoRollback              *bool  `xml:"AutoRollback,omitempty"`
	ScaleInProtectedInstances string `xml:"ScaleInProtectedInstances,omitempty"`
	StandbyInstances          string `xml:"StandbyInstances,omitempty"`
	// Checkpoints are only read, to refuse them: a list tagged for XML would
	// put an empty element in every response.
	CheckpointPercentages []int     `xml:"-"`
	CheckpointDelay       *int      `xml:"CheckpointDelay,omitempty"`
	BakeTime              *int      `xml:"BakeTime,omitempty"`
	AlarmSpecification    *presence `xml:"AlarmSpecification,omitempty"`
}

// DesiredConfiguration is what an instance refresh moves a group to.
type DesiredConfiguration struct {
	LaunchTemplate       *LaunchTemplateSpecification `xml:"LaunchTemplate,omitempty"`
	MixedInstancesPolicy *MixedInstancesPolicy        `xml:"MixedInstancesPolicy,omitempty"`
}

// RollbackDetails say why an instance refresh rolled back, and how far it was.
type RollbackDetails struct {
	RollbackReason               string    `xml:"RollbackReason"`
	RollbackStartTime            time.Time `xml:"RollbackStartTime"`
	PercentageCompleteOnRollback int       `xml:"PercentageCompleteOnRollback"`
	InstancesToUpdateOnRollback  int       `xml:"InstancesToUpdateOnRollback"`
}

// InstanceRefresh is what DescribeInstanceRefreshes reports of a refresh.
type InstanceRefresh struct {
	InstanceRefreshID    string                `xml:"InstanceRefreshId"`
	AutoScalingGroupName string                `xml:"AutoScalingGroupName"`
	Status               string                `xml:"Status"`
	StatusReason         string                `xml:"StatusReason,omitempty"`
	StartTime            time.Time             `xml:"StartTime"`
	EndTime              *time.Time            `xml:"EndTime,omitempty"`
	PercentageComplete   int                   `xml:"PercentageComplete"`
	InstancesToUpdate    int                   `xml:"InstancesToUpdate"`
	Preferences          *RefreshPreferences   `xml:"Preferences,omitempty"`
	DesiredConfiguration *DesiredConfiguration `xml:"DesiredConfiguration,omitempty"`
	RollbackDetails      *RollbackDetails      `xml:"RollbackDetails,omitempty"`
	Strategy             string                `xml:"Strategy"`
}

// NewRefresh asks to start an instance refresh.
type NewRefresh struct {
	Request *StartInstanceRefreshRequest
	// Template is the launch template version instances are matched against,
	// set when the request asks for skip matching.
	Template *Template
	// Current is the launch template version of the group, set when the
	// request asks for auto rollback.
	Current *Template
}

// instanceRefresh is what kumo holds about an instance refresh.
type instanceRefresh struct {
	// InstanceRefresh is what is reported; its progress is set once it ends.
	InstanceRefresh

	// Target is the launch source the refresh moves the group to, or nil
	// without a desired configuration.
	Target *DesiredConfiguration
	// Generation is that of the configuration the refresh launches.
	Generation int
	// Total is how many instances were to be replaced at the start.
	Total int
	// Desired is the desired capacity of the group at the start.
	Desired int
	// StalledSince is when a replacement first failed, until one gets ready.
	StalledSince *time.Time
	// ProtectedSince is when only instances protected from scale in were left.
	ProtectedSince *time.Time
	// TimedOut is set once a replacement fails refreshTimeout or more after
	// StalledSince, with none launched before it still on its way.
	TimedOut bool
}

// restartClock forgets how long the refresh has made no progress.
func (f *instanceRefresh) restartClock() {
	f.StalledSince, f.ProtectedSince, f.TimedOut = nil, nil, false
}

// forgotten reports whether the refresh ended and is too old to be listed.
func (f *instanceRefresh) forgotten(now time.Time) bool {
	return !f.active() && now.Sub(f.StartTime) > refreshHistory
}

// active reports whether the refresh has not ended.
func (f *instanceRefresh) active() bool {
	return f.EndTime == nil
}

// activeRefresh returns the refresh of the group that has not ended, or nil.
func (r *groupRecord) activeRefresh() *instanceRefresh {
	if n := len(r.Refreshes); n > 0 && r.Refreshes[n-1].active() {
		return r.Refreshes[n-1]
	}

	return nil
}

// launching returns the configuration instances launch from now: that of the
// group, or the desired one of a refresh under way.
func (r *groupRecord) launching() *Group {
	refresh := r.activeRefresh()
	if refresh == nil || refresh.Target == nil || (refresh.Status != refreshPending && refresh.Status != refreshInProgress) {
		return &r.Group
	}

	group := r.Group
	useTarget(&group, refresh.Target)

	return &group
}

// useTarget makes g launch from the target of a refresh.
func useTarget(g *Group, target *DesiredConfiguration) {
	g.LaunchConfigurationName = ""
	g.LaunchTemplate, g.MixedInstancesPolicy = target.LaunchTemplate, target.MixedInstancesPolicy
}

// checkRefreshPreferences fails preferences that are out of range or ask for
// what kumo does not do.
func checkRefreshPreferences(p *RefreshPreferences) error {
	switch {
	case len(p.CheckpointPercentages) > 0 || p.CheckpointDelay != nil:
		return validationError("Checkpoints are not supported by kumo")
	case p.BakeTime != nil && *p.BakeTime != 0:
		return validationError("BakeTime is not supported by kumo")
	case p.AlarmSpecification != nil:
		return validationError("AlarmSpecification is not supported by kumo")
	case p.InstanceWarmup != nil && *p.InstanceWarmup < 0:
		return validationError("InstanceWarmup must not be negative")
	case p.ScaleInProtectedInstances != "" && !slices.Contains([]string{choiceRefresh, choiceIgnore, choiceWait}, p.ScaleInProtectedInstances):
		return validationError("Invalid ScaleInProtectedInstances: %s", p.ScaleInProtectedInstances)
	// kumo has no Standby state, so the choice has nothing to act on.
	case p.StandbyInstances != "" && !slices.Contains([]string{choiceTerminate, choiceIgnore, choiceWait}, p.StandbyInstances):
		return validationError("Invalid StandbyInstances: %s", p.StandbyInstances)
	default:
		return checkHealthyPercentages(p.MinHealthyPercentage, p.MaxHealthyPercentage)
	}
}

func checkHealthyPercentages(low, high *int) error {
	switch {
	case low != nil && (*low < 0 || *low > maxMinHealthy):
		return validationError("MinHealthyPercentage must be 0 to %d", maxMinHealthy)
	case high == nil:
		return nil
	case low == nil:
		return validationError("MaxHealthyPercentage requires MinHealthyPercentage")
	case *high < minMaxHealthy || *high > maxMaxHealthy || *high-*low > maxHealthySpread:
		return validationError("MaxHealthyPercentage must be %d to %d, at most %d above MinHealthyPercentage", minMaxHealthy, maxMaxHealthy, maxHealthySpread)
	default:
		return nil
	}
}

// withDefaults fills the preferences the request left out from the group.
// MaxHealthyPercentage stays out, as leaving it out changes the order of the
// replacements.
func withDefaults(request *RefreshPreferences, g *Group) *RefreshPreferences {
	p := RefreshPreferences{}
	if request != nil {
		p = *request
	}

	if policy := g.InstanceMaintenancePolicy; policy != nil {
		assignNil(&p.MinHealthyPercentage, *policy.MinHealthyPercentage)
		assignNil(&p.MaxHealthyPercentage, *policy.MaxHealthyPercentage)
	}

	assignNil(&p.MinHealthyPercentage, defaultMinHealthy)
	assignNil(&p.SkipMatching, false)
	assignNil(&p.AutoRollback, false)

	warmup := g.HealthCheckGracePeriod
	if g.DefaultInstanceWarmup != nil {
		warmup = *g.DefaultInstanceWarmup
	}

	assignNil(&p.InstanceWarmup, warmup)

	if p.ScaleInProtectedInstances == "" {
		p.ScaleInProtectedInstances = choiceWait
	}

	if p.StandbyInstances == "" {
		p.StandbyInstances = choiceWait
	}

	return &p
}

// assignNil stores value in dst when the request left it out.
func assignNil[T any](dst **T, value T) {
	if *dst == nil {
		*dst = &value
	}
}

// StartInstanceRefresh starts replacing the instances of a group and returns
// the ID of the refresh.
func (m *MemoryStorage) StartInstanceRefresh(_ context.Context, in *NewRefresh) (string, error) {
	req := in.Request

	var id string

	err := m.withGroup(req.AutoScalingGroupName, func(r *groupRecord) error {
		if r.activeRefresh() != nil {
			return newError(codeRefreshInProgress, "An Instance Refresh is already in progress and blocks the execution of this Instance Refresh.")
		}

		refresh, err := m.newRefreshLocked(r, req)
		if err != nil {
			return err
		}

		if err := checkRollbackAllowed(&r.Group, refresh, in.Current); err != nil {
			return err
		}

		r.Generation++
		refresh.Generation = r.Generation

		for _, inst := range r.Instances {
			inst.Kept = *refresh.Preferences.SkipMatching && matches(inst, r, refresh, in.Template)
		}

		refresh.Total = r.count(func(i *instance) bool { return i.counted() && refresh.outdated(i) })
		refresh.Desired = r.Group.DesiredCapacity

		r.Refreshes = slices.DeleteFunc(r.Refreshes, func(old *instanceRefresh) bool { return old.forgotten(m.now()) })
		r.Refreshes = append(r.Refreshes, refresh)
		id = refresh.InstanceRefreshID

		return nil
	})

	return id, err
}

// newRefreshLocked checks a request against the group and records it.
func (m *MemoryStorage) newRefreshLocked(r *groupRecord, req *StartInstanceRefreshRequest) (*instanceRefresh, error) {
	if req.Strategy != "" && req.Strategy != strategyRolling {
		return nil, validationError("Strategy %s is not supported by kumo, use %s", req.Strategy, strategyRolling)
	}

	if p := req.Preferences; p != nil {
		if err := checkRefreshPreferences(p); err != nil {
			return nil, err
		}
	}

	// The percentages of the request and of the maintenance policy of the group
	// have to agree.
	preferences := withDefaults(req.Preferences, &r.Group)
	if err := checkHealthyPercentages(preferences.MinHealthyPercentage, preferences.MaxHealthyPercentage); err != nil {
		return nil, err
	}

	refresh := &instanceRefresh{InstanceRefresh: InstanceRefresh{
		InstanceRefreshID:    newID(),
		AutoScalingGroupName: r.Group.AutoScalingGroupName,
		Status:               refreshPending,
		StartTime:            m.now(),
		Preferences:          preferences,
		DesiredConfiguration: req.DesiredConfiguration,
		Strategy:             strategyRolling,
	}}

	target := r.Group
	if d := req.DesiredConfiguration; d != nil {
		if err := applyLaunchSource(&target, &GroupSettings{LaunchTemplate: d.LaunchTemplate, MixedInstancesPolicy: d.MixedInstancesPolicy}); err != nil {
			return nil, err
		}

		if r.WarmPool != nil && !r.WarmPoolDeleting {
			if err := checkWarmPoolPolicy(&target); err != nil {
				return nil, err
			}
		}

		refresh.Target = &DesiredConfiguration{LaunchTemplate: target.LaunchTemplate, MixedInstancesPolicy: target.MixedInstancesPolicy}
	}

	if *refresh.Preferences.SkipMatching && templateOf(&target) == nil {
		return nil, validationError("SkipMatching requires a launch template")
	}

	return refresh, nil
}

// checkRollbackAllowed fails a refresh that asks for a rollback AWS does not
// do: without a desired configuration, or back to a template version that moves
// or takes its image from a parameter. The current template is that of the
// group.
func checkRollbackAllowed(g *Group, refresh *instanceRefresh, current *Template) error {
	if !*refresh.Preferences.AutoRollback {
		return nil
	}

	if refresh.Target == nil {
		return validationError("The AutoRollback parameter cannot be set to true when the DesiredConfiguration parameter is empty")
	}

	if cause := unreturnable(g, current); cause != "" {
		return validationError("AutoRollback is not supported when %s", cause)
	}

	return nil
}

// unreturnable says why instances cannot be launched again as the group
// launches them, or returns "". The current template is that of the group.
func unreturnable(g *Group, current *Template) string {
	if t := templateOf(g); t != nil && slices.Contains([]string{"", versionLatest, versionDefault}, t.Version) {
		return "the Auto Scaling group uses the $Latest or $Default version of its launch template"
	}

	if current != nil && strings.HasPrefix(current.ImageID, parameterImagePrefix) {
		return "the launch template of the Auto Scaling group uses a Systems Manager parameter for ImageId"
	}

	return ""
}

// RollbackInstanceRefresh turns the refresh under way back to the
// configuration the group had and returns its ID. The current template is that
// of the group, nil if it launches from a launch configuration.
func (m *MemoryStorage) RollbackInstanceRefresh(_ context.Context, group string, current *Template) (string, error) {
	var id string

	err := m.withGroup(group, func(r *groupRecord) error {
		refresh := r.activeRefresh()

		switch {
		case refresh == nil || refresh.Status == refreshCancelling:
			return newError(codeNoActiveRefresh, "No in progress or pending Instance Refresh found for Auto Scaling group %s", group)
		case refresh.RollbackDetails != nil:
			return validationError("A rollback of the instance refresh is already in progress")
		case refresh.Target == nil:
			return newError(codeIrreversibleRefresh, "The instance refresh has no desired configuration to roll back from")
		}

		if cause := unreturnable(&r.Group, current); cause != "" {
			return newError(codeIrreversibleRefresh, "A rollback is not supported when %s", cause)
		}

		id = refresh.InstanceRefreshID

		m.startRollbackLocked(r, refresh, "A user requested the rollback.")

		return nil
	})

	return id, err
}

// matches reports whether the instance already is what the refresh would
// launch in its place.
func matches(inst *instance, r *groupRecord, refresh *instanceRefresh, template *Template) bool {
	if template == nil || inst.LaunchTemplate == nil {
		return false
	}

	target := r.Group
	if refresh.Target != nil {
		useTarget(&target, refresh.Target)
	}

	types := overridesOf(&target)
	if len(types) == 0 {
		types = []string{template.InstanceType}
	}

	return inst.LaunchTemplate.LaunchTemplateID == template.ID && inst.LaunchTemplate.Version == template.Version &&
		slices.Contains(types, inst.InstanceType)
}

// CancelInstanceRefresh stops the refresh or rollback under way and returns its
// ID. With wait it is Cancelled once the launches and terminations in flight
// are done.
func (m *MemoryStorage) CancelInstanceRefresh(_ context.Context, group string, wait bool) (string, error) {
	var id string

	err := m.withGroup(group, func(r *groupRecord) error {
		refresh := r.activeRefresh()
		if refresh == nil {
			return newError(codeNoActiveRefresh, "No in progress or pending Instance Refresh found for Auto Scaling group %s", group)
		}

		id = refresh.InstanceRefreshID

		// What is in flight is what was at the first cancel.
		if refresh.Status != refreshCancelling {
			refresh.Status = refreshCancelling

			m.releaseAheadLocked(r, refresh, 0)
			markInFlight(r)
		}

		if !wait {
			m.finishRefreshLocked(r, refresh, refreshCancelled)
		}

		return nil
	})

	return id, err
}

// markInFlight marks the instances of the group that are launching or leaving,
// which a cancelled refresh waits for.
func markInFlight(r *groupRecord) {
	for _, inst := range r.Instances {
		inst.InFlight = !inst.Warm && (inst.busy || inst.leaving() || strings.HasPrefix(inst.Phase, phasePending))
	}
}

// InstanceRefreshes returns the refreshes of a group, the newest first.
func (m *MemoryStorage) InstanceRefreshes(_ context.Context, group string) ([]*InstanceRefresh, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	r, ok := m.GroupRecords[group]
	if !ok {
		return nil, groupNotFound(group)
	}

	out := make([]*InstanceRefresh, 0, len(r.Refreshes))

	for _, refresh := range slices.Backward(r.Refreshes) {
		if refresh.forgotten(m.now()) {
			continue
		}

		view := clone(refresh.InstanceRefresh)
		if refresh.active() {
			view.PercentageComplete, view.InstancesToUpdate = m.progressLocked(r, refresh)
		}

		out = append(out, &view)
	}

	return out, nil
}
