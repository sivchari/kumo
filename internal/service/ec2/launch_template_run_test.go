package ec2

import (
	"net/url"
	"testing"
)

func TestMergeLaunchParams_RequestOverridesTemplate(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		data    string
		request string
		want    string
	}{
		{
			name:    "a structure merges member by member",
			data:    "InstanceType=t3.micro&Placement.AvailabilityZone=a&RamDiskId=ari-1",
			request: "InstanceType=t3.small&Placement.Tenancy=default",
			want:    "InstanceType=t3.small&Placement.AvailabilityZone=a&Placement.Tenancy=default&RamdiskId=ari-1",
		},
		{
			name:    "security groups are replaced whichever way they are named",
			data:    "SecurityGroupId.1=sg-1&SecurityGroupId.2=sg-2",
			request: "SecurityGroup.1=web",
			want:    "SecurityGroup.1=web",
		},
		{
			name:    "an instance profile is replaced as a whole",
			data:    "IamInstanceProfile.Arn=arn-template",
			request: "IamInstanceProfile.Name=mine",
			want:    "IamInstanceProfile.Name=mine",
		},
		{
			name: "block device mappings merge by device name",
			data: "BlockDeviceMapping.1.DeviceName=a&BlockDeviceMapping.1.Ebs.VolumeSize=8" +
				"&BlockDeviceMapping.1.Ebs.VolumeType=gp3&BlockDeviceMapping.2.DeviceName=b",
			request: "BlockDeviceMapping.1.DeviceName=c&BlockDeviceMapping.2.DeviceName=a&BlockDeviceMapping.2.Ebs.VolumeSize=20",
			want: "BlockDeviceMapping.1.DeviceName=a&BlockDeviceMapping.1.Ebs.VolumeSize=20&BlockDeviceMapping.1.Ebs.VolumeType=gp3" +
				"&BlockDeviceMapping.2.DeviceName=b&BlockDeviceMapping.3.DeviceName=c",
		},
		{
			name:    "a template interface without a device index is the primary one",
			data:    "NetworkInterface.1.SubnetId=subnet-1&NetworkInterface.1.SecurityGroupId.1=sg-1&NetworkInterface.1.SecurityGroupId.2=sg-2",
			request: "NetworkInterface.1.DeviceIndex=0&NetworkInterface.1.SecurityGroupId.1=sg-3",
			want:    "NetworkInterface.1.DeviceIndex=0&NetworkInterface.1.SecurityGroupId.1=sg-3&NetworkInterface.1.SubnetId=subnet-1",
		},
		{
			name: "tags merge by resource type and key",
			data: "TagSpecification.1.ResourceType=instance&TagSpecification.1.Tag.1.Key=Owner&TagSpecification.1.Tag.1.Value=a" +
				"&TagSpecification.1.Tag.2.Key=Env&TagSpecification.1.Tag.2.Value=test",
			request: "TagSpecification.1.ResourceType=instance&TagSpecification.1.Tag.1.Key=Owner&TagSpecification.1.Tag.1.Value=b",
			want: "TagSpecification.1.ResourceType=instance&TagSpecification.1.Tag.1.Key=Owner&TagSpecification.1.Tag.1.Value=b" +
				"&TagSpecification.1.Tag.2.Key=Env&TagSpecification.1.Tag.2.Value=test",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := mergeLaunchParams(parseParams(t, tt.data), parseParams(t, tt.request)).Encode()
			if want := parseParams(t, tt.want).Encode(); got != want {
				t.Errorf("merged = %s, want %s", got, want)
			}
		})
	}
}

func TestInheritLaunchData_ReplacesTopLevelAndDropsSnapshots(t *testing.T) {
	t.Parallel()

	source := parseParams(t, "ImageId=ami-1&Placement.AvailabilityZone=a&Placement.Tenancy=default&KeyName=k")
	specified := parseParams(t, "Placement.Tenancy=dedicated")

	got := inheritLaunchData(source, specified).Encode()
	if want := parseParams(t, "ImageId=ami-1&KeyName=k&Placement.Tenancy=dedicated").Encode(); got != want {
		t.Errorf("inherited = %s, want %s", got, want)
	}

	source = parseParams(t, "BlockDeviceMapping.1.DeviceName=a&BlockDeviceMapping.1.Ebs.SnapshotId=snap-1")

	got = inheritLaunchData(source, url.Values{}).Encode()
	if want := parseParams(t, "BlockDeviceMapping.1.DeviceName=a").Encode(); got != want {
		t.Errorf("inherited = %s, want %s", got, want)
	}
}

func parseParams(t *testing.T, query string) url.Values {
	t.Helper()

	values, err := url.ParseQuery(query)
	if err != nil {
		t.Fatalf("failed to parse %q: %v", query, err)
	}

	return values
}
