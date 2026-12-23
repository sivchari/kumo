package autoscaling

import (
	"context"
	"encoding/base64"
	"fmt"
)

const (
	maxNameLength          = 255
	maxUserDataBytes       = 16384
	defaultConfigsPageSize = 50
	maxConfigsPageSize     = 100
)

type describeLaunchConfigurationsResult struct {
	LaunchConfigurations []*LaunchConfiguration `xml:"LaunchConfigurations>member"`
	NextToken            string                 `xml:"NextToken,omitempty"`
}

func (s *Service) launchConfigurationOperations() map[string]operation {
	return map[string]operation{
		"CreateLaunchConfiguration":    handle(s.createLaunchConfiguration),
		"DeleteLaunchConfiguration":    handle(s.deleteLaunchConfiguration),
		"DescribeLaunchConfigurations": handle(s.describeLaunchConfigurations),
	}
}

func (s *Service) createLaunchConfiguration(ctx context.Context, req *CreateLaunchConfigurationRequest) (any, error) {
	lc := &req.LaunchConfiguration

	if req.InstanceID != "" {
		derived, _, err := s.compute.LaunchConfigurationOf(ctx, req.InstanceID)
		if err != nil {
			return nil, invalidInstanceID(req.InstanceID)
		}

		overlay(derived, lc)
		lc = derived
	}

	if err := checkLaunchConfiguration(lc); err != nil {
		return nil, err
	}

	if err := s.storage.CreateLaunchConfiguration(ctx, lc); err != nil {
		return nil, fmt.Errorf("failed to create the launch configuration: %w", err)
	}

	return noResult{}, nil
}

// overlay puts the members a request names over those derived from an
// instance.
func overlay(derived, req *LaunchConfiguration) {
	derived.LaunchConfigurationName = req.LaunchConfigurationName
	assignSet(&derived.ImageID, req.ImageID)
	assignSet(&derived.InstanceType, req.InstanceType)
	assignSet(&derived.KeyName, req.KeyName)
	assignSet(&derived.UserData, req.UserData)
	assignSet(&derived.IAMInstanceProfile, req.IAMInstanceProfile)
	assignSet(&derived.SpotPrice, req.SpotPrice)
	assignSet(&derived.PlacementTenancy, req.PlacementTenancy)
	assignSet(&derived.InstanceMonitoring, req.InstanceMonitoring)
	assignSet(&derived.MetadataOptions, req.MetadataOptions)
	assignSet(&derived.AssociatePublicIPAddress, req.AssociatePublicIPAddress)
	assignSet(&derived.EBSOptimized, req.EBSOptimized)

	if len(req.SecurityGroups) > 0 {
		derived.SecurityGroups = req.SecurityGroups
	}

	if len(req.BlockDeviceMappings) > 0 {
		derived.BlockDeviceMappings = req.BlockDeviceMappings
	}
}

// checkLaunchConfiguration checks a new launch configuration and fills its
// defaults.
func checkLaunchConfiguration(lc *LaunchConfiguration) error {
	switch {
	case lc.LaunchConfigurationName == "" || len(lc.LaunchConfigurationName) > maxNameLength:
		return validationError("LaunchConfigurationName must have 1 to %d characters", maxNameLength)
	case lc.ImageID == "":
		return required("ImageId")
	case lc.InstanceType == "":
		return required("InstanceType")
	}

	data, err := base64.StdEncoding.DecodeString(lc.UserData)
	if err != nil {
		return validationError("UserData must be base64 encoded")
	}

	if len(data) > maxUserDataBytes {
		return validationError("UserData is limited to %d bytes", maxUserDataBytes)
	}

	if lc.InstanceMonitoring == nil {
		enabled := true
		lc.InstanceMonitoring = &InstanceMonitoring{Enabled: &enabled}
	}

	return nil
}

func (s *Service) deleteLaunchConfiguration(ctx context.Context, req *LaunchConfigurationNameRequest) (any, error) {
	if req.LaunchConfigurationName == "" {
		return nil, required("LaunchConfigurationName")
	}

	if err := s.storage.DeleteLaunchConfiguration(ctx, req.LaunchConfigurationName); err != nil {
		return nil, fmt.Errorf("failed to delete the launch configuration: %w", err)
	}

	return noResult{}, nil
}

func (s *Service) describeLaunchConfigurations(ctx context.Context, req *DescribeLaunchConfigurationsRequest) (any, error) {
	all, err := s.storage.DescribeLaunchConfigurations(ctx, req.LaunchConfigurationNames)
	if err != nil {
		return nil, fmt.Errorf("failed to list launch configurations: %w", err)
	}

	page, next, err := paginate(all, req.Page, defaultConfigsPageSize, maxConfigsPageSize)
	if err != nil {
		return nil, err
	}

	return &describeLaunchConfigurationsResult{LaunchConfigurations: page, NextToken: next}, nil
}
