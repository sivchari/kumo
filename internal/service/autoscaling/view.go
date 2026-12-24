package autoscaling

import (
	"cmp"
	"context"
	"maps"
	"slices"
	"time"
)

const (
	granularityMinute    = "1Minute"
	groupStatusDeleting  = "Delete in progress"
	warmPoolPendingPurge = "PendingDelete"
	trafficSourceELBv2   = "elbv2"
	trafficStateAdded    = "Added"
	trafficStateInUse    = "InService"
	resourceTypeGroup    = "auto-scaling-group"
)

// GroupView is a group as DescribeAutoScalingGroups reports it.
type GroupView struct {
	Group

	Instances             []GroupInstance    `xml:"Instances>member"`
	Tags                  []Tag              `xml:"Tags>member,omitempty"`
	SuspendedProcesses    []SuspendedProcess `xml:"SuspendedProcesses>member,omitempty"`
	EnabledMetrics        []EnabledMetric    `xml:"EnabledMetrics>member,omitempty"`
	TrafficSources        []TrafficSource    `xml:"TrafficSources>member,omitempty"`
	WarmPoolConfiguration *WarmPoolView      `xml:"WarmPoolConfiguration,omitempty"`
	WarmPoolSize          *int               `xml:"WarmPoolSize,omitempty"`
	// WarmInstances are the instances of the warm pool.
	WarmInstances []GroupInstance `xml:"-"`
}

// GroupInstance is an instance of a group.
type GroupInstance struct {
	InstanceID              string `xml:"InstanceId"`
	InstanceType            string `xml:"InstanceType,omitempty"`
	AvailabilityZone        string `xml:"AvailabilityZone"`
	LifecycleState          string `xml:"LifecycleState"`
	HealthStatus            string `xml:"HealthStatus"`
	LaunchConfigurationName string `xml:"LaunchConfigurationName,omitempty"`
	// LaunchTemplate is the template version the instance was launched from.
	LaunchTemplate       *LaunchTemplateSpecification `xml:"LaunchTemplate,omitempty"`
	ProtectedFromScaleIn bool                         `xml:"ProtectedFromScaleIn"`
}

// SuspendedProcess is a suspended scaling process.
type SuspendedProcess struct {
	ProcessName      string `xml:"ProcessName"`
	SuspensionReason string `xml:"SuspensionReason"`
}

// EnabledMetric is a group metric whose collection is enabled.
type EnabledMetric struct {
	Metric      string `xml:"Metric"`
	Granularity string `xml:"Granularity"`
}

// WarmPoolView is a warm pool as reported.
type WarmPoolView struct {
	WarmPool

	Status string `xml:"Status,omitempty"`
}

// Groups returns the named groups, or all of them, in name order. Unknown
// names are left out.
func (m *MemoryStorage) Groups(_ context.Context, names []string) ([]*GroupView, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	out := []*GroupView{}

	for _, name := range m.groupNamesLocked() {
		if len(names) == 0 || slices.Contains(names, name) {
			out = append(out, viewOf(m.GroupRecords[name]))
		}
	}

	return out, nil
}

// Group returns the named group.
func (m *MemoryStorage) Group(_ context.Context, name string) (*GroupView, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	r, ok := m.GroupRecords[name]
	if !ok {
		return nil, groupNotFound(name)
	}

	return viewOf(r), nil
}

// GroupOf returns the name of the group the instance belongs to, or "".
func (m *MemoryStorage) GroupOf(_ context.Context, instanceID string) string {
	m.mu.Lock()
	defer m.mu.Unlock()

	if r, _ := m.findInstanceLocked(instanceID); r != nil {
		return r.Group.AutoScalingGroupName
	}

	return ""
}

func (m *MemoryStorage) findInstanceLocked(id string) (*groupRecord, *instance) {
	for _, r := range m.GroupRecords {
		if inst := r.instance(id); inst != nil {
			return r, inst
		}
	}

	return nil, nil
}

// viewOf builds the report of a group. Instances still being launched have no
// ID and are left out.
func viewOf(r *groupRecord) *GroupView {
	view := &GroupView{
		Group:          *clone(&r.Group),
		Instances:      []GroupInstance{},
		Tags:           clone(r.Tags),
		TrafficSources: trafficSourcesOf(&r.Group),
	}

	for _, inst := range sortedInstances(r) {
		if inst.ID == "" {
			continue
		}

		if inst.Warm {
			view.WarmInstances = append(view.WarmInstances, instanceView(inst))
		} else {
			view.Instances = append(view.Instances, instanceView(inst))
		}
	}

	for _, name := range slices.Sorted(maps.Keys(r.Suspended)) {
		view.SuspendedProcesses = append(view.SuspendedProcesses, SuspendedProcess{
			ProcessName:      name,
			SuspensionReason: "User suspended at " + r.Suspended[name].Format(time.RFC3339),
		})
	}

	for _, metric := range r.EnabledMetrics {
		view.EnabledMetrics = append(view.EnabledMetrics, EnabledMetric{Metric: metric, Granularity: granularityMinute})
	}

	if r.WarmPool != nil {
		view.WarmPoolConfiguration = warmPoolView(r)
		size := len(view.WarmInstances)
		view.WarmPoolSize = &size
	}

	return view
}

func warmPoolView(r *groupRecord) *WarmPoolView {
	view := &WarmPoolView{WarmPool: *clone(r.WarmPool)}
	if r.WarmPoolDeleting {
		view.Status = warmPoolPendingPurge
	}

	return view
}

// sortedInstances orders the instances as they were launched or attached.
func sortedInstances(r *groupRecord) []*instance {
	out := slices.Clone(r.Instances)
	slices.SortFunc(out, func(a, b *instance) int { return cmp.Compare(a.Key, b.Key) })

	return out
}

func instanceView(inst *instance) GroupInstance {
	return GroupInstance{
		InstanceID:              inst.ID,
		InstanceType:            inst.InstanceType,
		AvailabilityZone:        inst.AvailabilityZone,
		LifecycleState:          inst.lifecycleState(),
		HealthStatus:            inst.HealthStatus,
		LaunchConfigurationName: inst.LaunchConfigurationName,
		LaunchTemplate:          clone(inst.LaunchTemplate),
		ProtectedFromScaleIn:    inst.Protected,
	}
}

func trafficSourcesOf(g *Group) []TrafficSource {
	out := make([]TrafficSource, 0, len(g.TargetGroupARNs))
	for _, arn := range g.TargetGroupARNs {
		out = append(out, TrafficSource{Identifier: arn, Type: trafficSourceELBv2})
	}

	return out
}
