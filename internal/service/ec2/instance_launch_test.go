package ec2

import (
	"errors"
	"net/url"
	"reflect"
	"testing"
)

func ptrTo[T any](v T) *T { return &v }

// The form keys and address the launch tests repeat.
const (
	rootSizeKey    = "BlockDeviceMapping.1.Ebs.VolumeSize"
	deviceIndexKey = "NetworkInterface.1.DeviceIndex"
	mergedIP       = "10.9.9.9"
	mergedSubnet   = "subnet-merge"
)

func TestParseLaunchSettings(t *testing.T) {
	t.Parallel()

	form := url.Values{
		"UserData":                                    {"IyEvYmluL3No"},
		"DisableApiTermination":                       {valueTrue},
		"InstanceInitiatedShutdownBehavior":           {"terminate"},
		"Monitoring.Enabled":                          {valueTrue},
		"CreditSpecification.CpuCredits":              {"unlimited"},
		"CpuOptions.CoreCount":                        {"2"},
		"MetadataOptions.HttpTokens":                  {"required"},
		"MetadataOptions.HttpPutResponseHopLimit":     {"3"},
		"IamInstanceProfile.Name":                     {"launch-profile"},
		"BlockDeviceMapping.2.DeviceName":             {"/dev/sdg"},
		"BlockDeviceMapping.2.NoDevice":               {""},
		"BlockDeviceMapping.1.DeviceName":             {"/dev/xvda"},
		rootSizeKey:                                   {"30"},
		"BlockDeviceMapping.1.Ebs.Encrypted":          {valueTrue},
		"TagSpecification.1.ResourceType":             {"instance"},
		"TagSpecification.1.Tag.1.Key":                {"Role"},
		"TagSpecification.1.Tag.1.Value":              {"launch"},
		deviceIndexKey:                                {"0"},
		"NetworkInterface.1.SubnetId":                 {"subnet-launch"},
		"NetworkInterface.1.SecurityGroupId.2":        {"sg-launch-b"},
		"NetworkInterface.1.SecurityGroupId.1":        {"sg-launch-a"},
		"NetworkInterface.1.AssociatePublicIpAddress": {valueTrue},
	}

	want := &LaunchSettings{
		UserData:              "IyEvYmluL3No",
		DisableAPITermination: true,
		Monitoring:            true,
		ShutdownBehavior:      shutdownTerminate,
		CPUCredits:            cpuCreditsUnlimited,
		CPUCoreCount:          2,
		IamInstanceProfileARN: instanceProfileARN("launch-profile"),
		Metadata:              InstanceMetadata{HTTPTokens: metadataTokensRequired, HTTPPutResponseHops: 3},
		BlockDevices: []BlockDeviceSpec{
			{DeviceName: "/dev/xvda", HasEbs: true, Ebs: EbsBlockDeviceSpec{VolumeSize: ptrTo(30), Encrypted: ptrTo(true)}},
			{DeviceName: "/dev/sdg", NoDevice: true},
		},
		Network: LaunchNetwork{
			SubnetID:          "subnet-launch",
			SecurityGroupIDs:  []string{"sg-launch-a", "sg-launch-b"},
			AssociatePublicIP: ptrTo(true),
		},
		Tags: []Tag{{Key: "Role", Value: "launch"}},
	}

	got, err := parseLaunchSettings(form)
	if err != nil {
		t.Fatal(err)
	}

	if !reflect.DeepEqual(got, want) {
		t.Errorf("settings = %+v\nwant     %+v", got, want)
	}
}

func TestParseLaunchSettings_Errors(t *testing.T) {
	t.Parallel()

	const device = "BlockDeviceMapping.1.DeviceName"

	cases := map[string]url.Values{
		"flag":            {"DisableApiTermination": {"maybe"}},
		"user data":       {"UserData": {"%%%"}},
		"shutdown":        {"InstanceInitiatedShutdownBehavior": {"hibernate"}},
		"credits":         {"CreditSpecification.CpuCredits": {"burst"}},
		"tenancy":         {"Placement.Tenancy": {"shared"}},
		"core count":      {"CpuOptions.CoreCount": {"x"}},
		"hop limit":       {"MetadataOptions.HttpPutResponseHopLimit": {"0"}},
		"device name":     {rootSizeKey: {"8"}},
		"volume size":     {device: {"/dev/sdf"}, rootSizeKey: {"big"}},
		"delete flag":     {device: {"/dev/sdf"}, "BlockDeviceMapping.1.Ebs.DeleteOnTermination": {"x"}},
		"second device":   {deviceIndexKey: {"1"}},
		"existing eni":    {deviceIndexKey: {"0"}, "NetworkInterface.1.NetworkInterfaceId": {"eni-launch"}},
		"public ip value": {deviceIndexKey: {"0"}, "NetworkInterface.1.AssociatePublicIpAddress": {"x"}},
	}

	for name, form := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			_, err := parseLaunchSettings(form)

			var apiErr *Error
			if !errors.As(err, &apiErr) {
				t.Fatalf("error = %v, want an *Error", err)
			}
		})
	}
}

func mergedGroups() []string { return []string{"sg-merge"} }

func TestMergeLaunchNetwork(t *testing.T) {
	t.Parallel()

	req := &RunInstancesRequest{Launch: LaunchSettings{Network: LaunchNetwork{
		SubnetID: mergedSubnet, SecurityGroupIDs: mergedGroups(), PrivateIP: mergedIP,
	}}}

	if err := mergeLaunchNetwork(req); err != nil {
		t.Fatal(err)
	}

	if req.SubnetID != mergedSubnet || req.PrivateIPAddress != mergedIP || !reflect.DeepEqual(req.SecurityGroupIDs, mergedGroups()) {
		t.Errorf("request = %+v", req)
	}

	network := func(n LaunchNetwork) LaunchSettings { return LaunchSettings{Network: n} }

	conflicts := map[string]*RunInstancesRequest{
		"subnet": {SubnetID: "subnet-other", Launch: network(LaunchNetwork{SubnetID: mergedSubnet})},
		"groups": {SecurityGroupIDs: []string{"sg-other"}, Launch: network(LaunchNetwork{SecurityGroupIDs: mergedGroups()})},
		"names":  {SecurityGroups: []string{"merge"}, Launch: network(LaunchNetwork{SecurityGroupIDs: mergedGroups()})},
		"ip":     {PrivateIPAddress: "10.9.9.1", Launch: network(LaunchNetwork{PrivateIP: mergedIP})},
	}

	for name, conflict := range conflicts {
		var apiErr *Error
		if err := mergeLaunchNetwork(conflict); !errors.As(err, &apiErr) || apiErr.Code != errCodeInvalidParameterCombination {
			t.Errorf("%s: error = %v, want %s", name, err, errCodeInvalidParameterCombination)
		}
	}
}

func TestInstanceTypeCatalog(t *testing.T) {
	t.Parallel()

	seen := map[string]bool{}

	for i, it := range instanceTypeCatalog {
		if seen[it.InstanceType] {
			t.Errorf("%s is described twice", it.InstanceType)
		}

		seen[it.InstanceType] = true

		if i > 0 && instanceTypeCatalog[i-1].InstanceType >= it.InstanceType {
			t.Errorf("%s is out of order after %s", it.InstanceType, instanceTypeCatalog[i-1].InstanceType)
		}

		if it.DefaultCores*it.DefaultThreads != it.DefaultVCPUs {
			t.Errorf("%s: %d cores of %d threads are not %d vCPUs", it.InstanceType, it.DefaultCores, it.DefaultThreads, it.DefaultVCPUs)
		}

		if (it.Hypervisor == hypervisorNitro) != (it.Ebs != nil) {
			t.Errorf("%s: hypervisor %s with EBS info %v", it.InstanceType, it.Hypervisor, it.Ebs)
		}

		if len(it.ValidCores) > 0 && it.ValidCores[len(it.ValidCores)-1] != it.DefaultCores {
			t.Errorf("%s: valid cores %v do not end at the default %d", it.InstanceType, it.ValidCores, it.DefaultCores)
		}

		if it.IPv4PerInterface <= 0 || it.MaxNetworkIfaces <= 0 || it.MemoryMiB <= 0 {
			t.Errorf("%s: incomplete limits %+v", it.InstanceType, it)
		}
	}

	if lookupInstanceType("t99.micro") != nil || lookupInstanceType(instanceTypeCatalog[0].InstanceType) == nil {
		t.Error("lookupInstanceType does not tell described types from the rest")
	}
}

func TestResolveCPUCredits(t *testing.T) {
	t.Parallel()

	const (
		burstable = "t3.nano"
		fixed     = "c5.large"
	)

	cases := []struct {
		instanceType, requested, want string
		wantErr                       bool
	}{
		{burstable, "", cpuCreditsUnlimited, false},
		{"t2.nano", "", cpuCreditsStandard, false},
		{burstable, cpuCreditsStandard, cpuCreditsStandard, false},
		{fixed, "", "", false},
		{fixed, cpuCreditsStandard, "", true},
		{"x9.large", cpuCreditsStandard, cpuCreditsStandard, false},
	}

	for _, c := range cases {
		got, err := resolveCPUCredits(c.instanceType, c.requested)
		if (err != nil) != c.wantErr || got != c.want {
			t.Errorf("resolveCPUCredits(%q, %q) = %q, %v; want %q, error %v", c.instanceType, c.requested, got, err, c.want, c.wantErr)
		}
	}
}
