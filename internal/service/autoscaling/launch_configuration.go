package autoscaling

import (
	"context"
	"maps"
	"slices"
)

// Account quotas, at the AWS defaults.
const (
	maxGroups               = 200
	maxLaunchConfigurations = 200
)

// CreateLaunchConfiguration stores a launch configuration.
func (m *MemoryStorage) CreateLaunchConfiguration(_ context.Context, lc *LaunchConfiguration) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if err := m.checkNewLaunchConfigurationLocked(lc.LaunchConfigurationName); err != nil {
		return err
	}

	m.storeLaunchConfigurationLocked(lc)
	m.saveLocked()

	return nil
}

func (m *MemoryStorage) checkNewLaunchConfigurationLocked(name string) error {
	if _, ok := m.LaunchConfigurations[name]; ok {
		return newError(codeAlreadyExists, "Launch Configuration by this name already exists - A launch configuration already exists with the name %s", name)
	}

	if len(m.LaunchConfigurations) >= maxLaunchConfigurations {
		return newError(codeLimitExceeded, "You have reached the limit of %d launch configurations", maxLaunchConfigurations)
	}

	return nil
}

func (m *MemoryStorage) storeLaunchConfigurationLocked(lc *LaunchConfiguration) {
	stored := clone(lc)
	stored.CreatedTime = m.now()
	stored.LaunchConfigurationARN = m.arn("launchConfiguration:" + newID() + ":launchConfigurationName/" + stored.LaunchConfigurationName)

	m.LaunchConfigurations[stored.LaunchConfigurationName] = stored
}

// DescribeLaunchConfigurations returns the named launch configurations, or all
// of them, in name order. Unknown names are left out.
func (m *MemoryStorage) DescribeLaunchConfigurations(_ context.Context, names []string) ([]*LaunchConfiguration, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	out := []*LaunchConfiguration{}

	for _, name := range slices.Sorted(maps.Keys(m.LaunchConfigurations)) {
		if len(names) == 0 || slices.Contains(names, name) {
			out = append(out, clone(m.LaunchConfigurations[name]))
		}
	}

	return out, nil
}

// DeleteLaunchConfiguration deletes a launch configuration no group uses.
func (m *MemoryStorage) DeleteLaunchConfiguration(_ context.Context, name string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if _, ok := m.LaunchConfigurations[name]; !ok {
		return launchConfigurationNotFound(name)
	}

	for _, group := range m.groupNamesLocked() {
		if m.GroupRecords[group].Group.LaunchConfigurationName == name {
			return newError(codeResourceInUse, "Cannot delete launch configuration %s because it is attached to AutoScalingGroup %s", name, group)
		}
	}

	delete(m.LaunchConfigurations, name)
	m.saveLocked()

	return nil
}

// CountResources returns how many groups and launch configurations exist.
func (m *MemoryStorage) CountResources(_ context.Context) (groups, launchConfigurations int) {
	m.mu.Lock()
	defer m.mu.Unlock()

	return len(m.GroupRecords), len(m.LaunchConfigurations)
}

func launchConfigurationNotFound(name string) *Error {
	return validationError("Launch configuration name not found - Launch configuration %s not found", name)
}
