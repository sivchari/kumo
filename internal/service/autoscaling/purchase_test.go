package autoscaling

import (
	"context"
	"testing"
)

const (
	testTemplateID = "lt-1"
	testImageID    = "ami-1"
	testType       = "t3.micro"
)

// templateCompute is a fakeCompute that also launches from a launch template.
type templateCompute struct {
	*fakeCompute
}

func (templateCompute) Template(context.Context, *LaunchTemplateSpecification) (*Template, error) {
	return &Template{ID: testTemplateID, Name: testGroup, ImageID: testImageID, InstanceType: testType}, nil
}

func (c templateCompute) LaunchFromTemplate(ctx context.Context, launch *TemplateLaunch, at Placement, tags map[string]string) (*ComputeInstance, error) {
	instance, err := c.LaunchInstance(ctx, &LaunchConfiguration{InstanceType: launch.InstanceType}, at, tags)
	if err != nil {
		return nil, err
	}

	instance.Spot = launch.Spot != nil && *launch.Spot
	instance.LaunchTemplate = &LaunchTemplateSpecification{LaunchTemplateID: testTemplateID, Version: "1"}

	return instance, nil
}

func (f *fixture) distribute(percentage int, zones ...string) {
	f.t.Helper()

	base := 0

	err := f.storage.UpdateGroup(f.t.Context(), testGroup, &GroupChange{
		Settings: &GroupSettings{
			AvailabilityZones: zones,
			MixedInstancesPolicy: &MixedInstancesPolicy{
				LaunchTemplate: &MixedLaunchTemplate{
					LaunchTemplateSpecification: &LaunchTemplateSpecification{LaunchTemplateID: testTemplateID},
					Overrides:                   []LaunchTemplateOverride{{InstanceType: "t3.small"}},
				},
				InstancesDistribution: &InstancesDistribution{
					OnDemandBaseCapacity:                &base,
					OnDemandPercentageAboveBaseCapacity: &percentage,
				},
			},
		},
		Network: Network{Zones: []string{testZoneA, testZoneB}},
	})
	if err != nil {
		f.t.Fatal(err)
	}

	f.reconcile()
}

// mix counts the instances of the group by purchase option and zone.
func (f *fixture) mix() (onDemand, spot, zoneA, zoneB int) {
	f.storage.mu.Lock()
	defer f.storage.mu.Unlock()

	for _, inst := range f.storage.GroupRecords[testGroup].Instances {
		if inst.Spot {
			spot++
		} else {
			onDemand++
		}

		if inst.AvailabilityZone == testZoneA {
			zoneA++
		} else {
			zoneB++
		}
	}

	return onDemand, spot, zoneA, zoneB
}

func (f *fixture) assertMix(onDemand, spot, zoneA, zoneB int) {
	f.t.Helper()

	od, s, a, b := f.mix()
	if od != onDemand || s != spot || a != zoneA || b != zoneB {
		f.t.Errorf("on-demand %d, spot %d, zones %d/%d, want %d, %d, %d/%d", od, s, a, b, onDemand, spot, zoneA, zoneB)
	}
}

func TestReconcile_MixedDistributionKeepsProtectedInstances(t *testing.T) {
	t.Parallel()

	f := newFixture(t, 2)
	f.service.SetDependencies(templateCompute{f.compute}, nil, nil)
	f.reconcile()

	ids := make([]string, 0, len(f.view().Instances))
	for _, instance := range f.view().Instances {
		ids = append(ids, instance.InstanceID)
	}

	if err := f.storage.SetInstanceProtection(t.Context(), testGroup, ids, true); err != nil {
		t.Fatal(err)
	}

	f.distribute(0)
	f.assertMix(2, 0, 1, 1)

	if f.compute.launched != 2 {
		t.Errorf("launched %d instances, want no replacement of protected ones", f.compute.launched)
	}
}
