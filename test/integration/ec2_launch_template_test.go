//go:build integration

package integration

import (
	"context"
	"encoding/base64"
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	"github.com/aws/aws-sdk-go-v2/service/ec2/types"
	"github.com/aws/aws-sdk-go-v2/service/ssm"
	ssmtypes "github.com/aws/aws-sdk-go-v2/service/ssm/types"
	"github.com/sivchari/golden"
)

// launchTemplateIgnore are the fields that differ from run to run.
var launchTemplateIgnore = []string{"LaunchTemplateId", "CreateTime", "ResultMetadata"}

// assertLaunchTemplate compares output with a golden file, ignoring the
// dynamic fields.
func assertLaunchTemplate(t *testing.T, suffix string, output any) {
	t.Helper()

	golden.New(t, golden.WithIgnoreFields(launchTemplateIgnore...)).Assert(t.Name()+suffix, output)
}

// assertLaunchTemplateError compares the API error of a failed request with a
// golden file, with the template's ID masked.
func assertLaunchTemplateError(t *testing.T, suffix string, err error, templateID string) {
	t.Helper()

	apiErr := asEC2APIError(t, err)
	if templateID != "" {
		apiErr.Message = strings.ReplaceAll(apiErr.Message, templateID, "LAUNCH_TEMPLATE_ID")
	}

	golden.New(t).Assert(t.Name()+suffix, apiErr)
}

func createTestLaunchTemplate(
	t *testing.T, client *ec2.Client, input *ec2.CreateLaunchTemplateInput,
) *ec2.CreateLaunchTemplateOutput {
	t.Helper()

	out, err := client.CreateLaunchTemplate(t.Context(), input)
	if err != nil {
		t.Fatalf("failed to create launch template: %v", err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteLaunchTemplate(context.Background(), &ec2.DeleteLaunchTemplateInput{
			LaunchTemplateName: input.LaunchTemplateName,
		})
	})

	return out
}

func createTestLaunchTemplateVersion(
	t *testing.T, client *ec2.Client, input *ec2.CreateLaunchTemplateVersionInput,
) *ec2.CreateLaunchTemplateVersionOutput {
	t.Helper()

	out, err := client.CreateLaunchTemplateVersion(t.Context(), input)
	if err != nil {
		t.Fatalf("failed to create launch template version: %v", err)
	}

	return out
}

func describeTestLaunchTemplateVersions(
	t *testing.T, client *ec2.Client, input *ec2.DescribeLaunchTemplateVersionsInput,
) *ec2.DescribeLaunchTemplateVersionsOutput {
	t.Helper()

	out, err := client.DescribeLaunchTemplateVersions(t.Context(), input)
	if err != nil {
		t.Fatalf("failed to describe launch template versions: %v", err)
	}

	return out
}

func TestEC2_LaunchTemplate_Lifecycle(t *testing.T) {
	client := newEC2Client(t)
	ctx := t.Context()
	name := aws.String("it-lt-lifecycle")

	created := createTestLaunchTemplate(t, client, &ec2.CreateLaunchTemplateInput{
		LaunchTemplateName: name,
		VersionDescription: aws.String("first"),
		LaunchTemplateData: &types.RequestLaunchTemplateData{
			ImageId:      aws.String("ami-lifecycle"),
			InstanceType: types.InstanceTypeT3Micro,
			Placement:    &types.LaunchTemplatePlacementRequest{AvailabilityZone: aws.String(testZone)},
			BlockDeviceMappings: []types.LaunchTemplateBlockDeviceMappingRequest{{
				DeviceName: aws.String("/dev/xvda"),
				Ebs:        &types.LaunchTemplateEbsBlockDeviceRequest{SnapshotId: aws.String("snap-0a1b2c3d4e5f60001")},
			}},
		},
		TagSpecifications: []types.TagSpecification{{
			ResourceType: types.ResourceTypeLaunchTemplate,
			Tags:         []types.Tag{{Key: aws.String("Team"), Value: aws.String("a")}},
		}},
	})
	assertLaunchTemplate(t, "_create", created)

	id := created.LaunchTemplate.LaunchTemplateId

	assertLaunchTemplate(t, "_create_version_from_source", createTestLaunchTemplateVersion(t, client,
		&ec2.CreateLaunchTemplateVersionInput{
			LaunchTemplateId:   id,
			SourceVersion:      aws.String("1"),
			VersionDescription: aws.String("second"),
			// The placement given here replaces that of the source, zone and all.
			LaunchTemplateData: &types.RequestLaunchTemplateData{
				KeyName: aws.String("key"), InstanceType: types.InstanceTypeT3Medium,
				Placement: &types.LaunchTemplatePlacementRequest{Tenancy: types.TenancyDedicated},
			},
		}))

	assertLaunchTemplate(t, "_create_version_without_source", createTestLaunchTemplateVersion(t, client,
		&ec2.CreateLaunchTemplateVersionInput{
			LaunchTemplateName: name,
			LaunchTemplateData: &types.RequestLaunchTemplateData{InstanceType: types.InstanceTypeT3Small},
		}))

	modified, err := client.ModifyLaunchTemplate(ctx, &ec2.ModifyLaunchTemplateInput{
		LaunchTemplateId: id,
		DefaultVersion:   aws.String("2"),
	})
	if err != nil {
		t.Fatalf("failed to modify launch template: %v", err)
	}

	assertLaunchTemplate(t, "_modify", modified)

	assertLaunchTemplate(t, "_describe_latest_and_default", describeTestLaunchTemplateVersions(t, client,
		&ec2.DescribeLaunchTemplateVersionsInput{LaunchTemplateId: id, Versions: []string{"$Latest", "$Default"}}))

	_, err = client.DeleteLaunchTemplateVersions(ctx, &ec2.DeleteLaunchTemplateVersionsInput{
		LaunchTemplateId: id,
		Versions:         []string{"1", "2"},
	})
	assertLaunchTemplateError(t, "_delete_default_version", err, aws.ToString(id))

	deletedVersions, err := client.DeleteLaunchTemplateVersions(ctx, &ec2.DeleteLaunchTemplateVersionsInput{
		LaunchTemplateId: id,
		Versions:         []string{"3", "9"},
	})
	if err != nil {
		t.Fatalf("failed to delete launch template versions: %v", err)
	}

	assertLaunchTemplate(t, "_delete_versions", deletedVersions)

	assertLaunchTemplate(t, "_number_is_not_reused", createTestLaunchTemplateVersion(t, client,
		&ec2.CreateLaunchTemplateVersionInput{
			LaunchTemplateId:   id,
			LaunchTemplateData: &types.RequestLaunchTemplateData{InstanceType: types.InstanceTypeT3Large},
		}))

	deleted, err := client.DeleteLaunchTemplate(ctx, &ec2.DeleteLaunchTemplateInput{LaunchTemplateId: id})
	if err != nil {
		t.Fatalf("failed to delete launch template: %v", err)
	}

	assertLaunchTemplate(t, "_delete", deleted)

	_, err = client.DescribeLaunchTemplates(ctx, &ec2.DescribeLaunchTemplatesInput{
		LaunchTemplateIds: []string{aws.ToString(id)},
	})
	assertLaunchTemplateError(t, "_describe_deleted", err, aws.ToString(id))

	_, err = client.DeleteLaunchTemplate(ctx, &ec2.DeleteLaunchTemplateInput{LaunchTemplateName: name})
	assertLaunchTemplateError(t, "_delete_twice", err, "")
}

// TestEC2_LaunchTemplate_Data checks that every part of the template data is
// returned as it was given, including what kumo's instances do not model.
func TestEC2_LaunchTemplate_Data(t *testing.T) {
	client := newEC2Client(t)
	name := aws.String("it-lt-data")

	createTestLaunchTemplate(t, client, &ec2.CreateLaunchTemplateInput{
		LaunchTemplateName: name,
		LaunchTemplateData: &types.RequestLaunchTemplateData{
			ImageId:  aws.String("resolve:ssm:/golden/ami"),
			KernelId: aws.String("aki-1"),
			RamDiskId: aws.String(
				"ari-1"),
			UserData:              aws.String(base64.StdEncoding.EncodeToString([]byte("#!/bin/sh\n"))),
			DisableApiStop:        aws.Bool(false),
			DisableApiTermination: aws.Bool(true),
			EbsOptimized:          aws.Bool(true),
			SecurityGroupIds:      []string{"sg-1", "sg-2"},
			SecurityGroups:        []string{"web"},
			BlockDeviceMappings: []types.LaunchTemplateBlockDeviceMappingRequest{{
				DeviceName: aws.String("/dev/xvda"),
				Ebs: &types.LaunchTemplateEbsBlockDeviceRequest{
					VolumeSize: aws.Int32(20), VolumeType: types.VolumeTypeGp3, Encrypted: aws.Bool(true),
					Iops: aws.Int32(4000), Throughput: aws.Int32(200), DeleteOnTermination: aws.Bool(false),
				},
			}, {DeviceName: aws.String("/dev/sdf"), NoDevice: aws.String("")}},
			NetworkInterfaces: []types.LaunchTemplateInstanceNetworkInterfaceSpecificationRequest{{
				DeviceIndex:              aws.Int32(0),
				AssociatePublicIpAddress: aws.Bool(false),
				Groups:                   []string{"sg-3"},
				SubnetId:                 aws.String("subnet-1"),
				Ipv6Addresses:            []types.InstanceIpv6AddressRequest{{Ipv6Address: aws.String("2001:db8::1")}},
				PrivateIpAddresses: []types.PrivateIpAddressSpecification{
					{Primary: aws.Bool(true), PrivateIpAddress: aws.String("10.0.0.10")},
				},
			}},
			IamInstanceProfile: &types.LaunchTemplateIamInstanceProfileSpecificationRequest{Name: aws.String("web")},
			Monitoring:         &types.LaunchTemplatesMonitoringRequest{Enabled: aws.Bool(true)},
			Placement: &types.LaunchTemplatePlacementRequest{
				GroupName: aws.String("group"), PartitionNumber: aws.Int32(2), Tenancy: types.TenancyDefault,
			},
			CreditSpecification: &types.CreditSpecificationRequest{CpuCredits: aws.String("unlimited")},
			MetadataOptions: &types.LaunchTemplateInstanceMetadataOptionsRequest{
				HttpTokens: types.LaunchTemplateHttpTokensStateRequired, HttpPutResponseHopLimit: aws.Int32(2),
			},
			LicenseSpecifications: []types.LaunchTemplateLicenseConfigurationRequest{
				{LicenseConfigurationArn: aws.String("arn:aws:license-manager:us-east-1:000000000000:license-configuration:lic-1")},
			},
			TagSpecifications: []types.LaunchTemplateTagSpecificationRequest{{
				ResourceType: types.ResourceTypeInstance,
				Tags:         []types.Tag{{Key: aws.String("Name"), Value: aws.String("web")}},
			}},
		},
	})

	assertLaunchTemplate(t, "_describe", describeTestLaunchTemplateVersions(t, client,
		&ec2.DescribeLaunchTemplateVersionsInput{LaunchTemplateName: name}))

	requirements := aws.String("it-lt-requirements")

	createTestLaunchTemplate(t, client, &ec2.CreateLaunchTemplateInput{
		LaunchTemplateName: requirements,
		LaunchTemplateData: &types.RequestLaunchTemplateData{
			ImageId: aws.String("ami-requirements"),
			InstanceRequirements: &types.InstanceRequirementsRequest{
				VCpuCount:            &types.VCpuCountRangeRequest{Min: aws.Int32(2), Max: aws.Int32(4)},
				MemoryMiB:            &types.MemoryMiBRequest{Min: aws.Int32(4096)},
				MemoryGiBPerVCpu:     &types.MemoryGiBPerVCpuRequest{Min: aws.Float64(1.5)},
				CpuManufacturers:     []types.CpuManufacturer{types.CpuManufacturerIntel, types.CpuManufacturerAmd},
				AllowedInstanceTypes: []string{"m5.*"},
				BaselinePerformanceFactors: &types.BaselinePerformanceFactorsRequest{
					Cpu: &types.CpuPerformanceFactorRequest{
						References: []types.PerformanceFactorReferenceRequest{{InstanceFamily: aws.String("c5")}},
					},
				},
			},
		},
	})

	assertLaunchTemplate(t, "_describe_requirements", describeTestLaunchTemplateVersions(t, client,
		&ec2.DescribeLaunchTemplateVersionsInput{LaunchTemplateName: requirements}))

	_, err := client.RunInstances(t.Context(), &ec2.RunInstancesInput{
		LaunchTemplate: &types.LaunchTemplateSpecification{LaunchTemplateName: requirements},
		MinCount:       aws.Int32(1),
		MaxCount:       aws.Int32(1),
	})
	assertLaunchTemplateError(t, "_run_requirements", err, "")

	_, err = client.CreateLaunchTemplateVersion(t.Context(), &ec2.CreateLaunchTemplateVersionInput{
		LaunchTemplateName: name,
		SourceVersion:      aws.String("1"),
		ResolveAlias:       aws.Bool(true),
		LaunchTemplateData: &types.RequestLaunchTemplateData{KeyName: aws.String("key")},
	})
	assertLaunchTemplateError(t, "_resolve_alias", err, "")

	// The refused request keeps no version.
	assertLaunchTemplate(t, "_after_resolve_alias", describeTestLaunchTemplateVersions(t, client,
		&ec2.DescribeLaunchTemplateVersionsInput{LaunchTemplateName: name, Versions: []string{"$Latest"}}))
}

func TestEC2_LaunchTemplate_Describe(t *testing.T) {
	client := newEC2Client(t)
	ctx := t.Context()
	runTag := types.TagSpecification{
		ResourceType: types.ResourceTypeLaunchTemplate,
		Tags:         []types.Tag{{Key: aws.String("it-lt-describe"), Value: aws.String("yes")}},
	}

	for _, name := range []string{"it-lt-describe-a", "it-lt-describe-b"} {
		createTestLaunchTemplate(t, client, &ec2.CreateLaunchTemplateInput{
			LaunchTemplateName: aws.String(name),
			TagSpecifications:  []types.TagSpecification{runTag},
			LaunchTemplateData: &types.RequestLaunchTemplateData{ImageId: aws.String("ami-describe")},
		})
		createTestLaunchTemplateVersion(t, client, &ec2.CreateLaunchTemplateVersionInput{
			LaunchTemplateName: aws.String(name),
			LaunchTemplateData: &types.RequestLaunchTemplateData{
				ImageId:      aws.String("ami-describe"),
				InstanceType: types.InstanceTypeT3Micro,
			},
		})
	}

	tagged := types.Filter{Name: aws.String("tag:it-lt-describe"), Values: []string{"yes"}}

	first, err := client.DescribeLaunchTemplates(ctx, &ec2.DescribeLaunchTemplatesInput{
		Filters:    []types.Filter{tagged},
		MaxResults: aws.Int32(1),
	})
	if err != nil {
		t.Fatalf("failed to describe launch templates: %v", err)
	}

	assertLaunchTemplate(t, "_first_page", first)

	second, err := client.DescribeLaunchTemplates(ctx, &ec2.DescribeLaunchTemplatesInput{
		Filters:    []types.Filter{tagged},
		MaxResults: aws.Int32(1),
		NextToken:  first.NextToken,
	})
	if err != nil {
		t.Fatalf("failed to describe the next launch templates: %v", err)
	}

	assertLaunchTemplate(t, "_second_page", second)

	byName, err := client.DescribeLaunchTemplates(ctx, &ec2.DescribeLaunchTemplatesInput{
		Filters: []types.Filter{{Name: aws.String("launch-template-name"), Values: []string{"it-lt-describe-?"}}},
	})
	if err != nil {
		t.Fatalf("failed to describe launch templates by name: %v", err)
	}

	assertLaunchTemplate(t, "_name_wildcard", byName)

	name := aws.String("it-lt-describe-a")

	assertLaunchTemplate(t, "_min_version", describeTestLaunchTemplateVersions(t, client,
		&ec2.DescribeLaunchTemplateVersionsInput{LaunchTemplateName: name, MinVersion: aws.String("2")}))
	assertLaunchTemplate(t, "_max_version", describeTestLaunchTemplateVersions(t, client,
		&ec2.DescribeLaunchTemplateVersionsInput{LaunchTemplateName: name, MaxVersion: aws.String("1")}))
	assertLaunchTemplate(t, "_instance_type_filter", describeTestLaunchTemplateVersions(t, client,
		&ec2.DescribeLaunchTemplateVersionsInput{
			LaunchTemplateName: name,
			Filters:            []types.Filter{{Name: aws.String("instance-type"), Values: []string{"t3.*"}}},
		}))
	// Without a template, $Latest describes the latest version of all of them.
	assertLaunchTemplate(t, "_latest_of_all", describeTestLaunchTemplateVersions(t, client,
		&ec2.DescribeLaunchTemplateVersionsInput{
			Versions: []string{"$Latest"},
			Filters:  []types.Filter{{Name: aws.String("image-id"), Values: []string{"ami-describe"}}},
		}))
}

// putTestImageParameter stores a parameter that starts at version 1.
func putTestImageParameter(t *testing.T, name, value string) {
	t.Helper()

	client := newSSMClient(t)

	_, _ = client.DeleteParameter(t.Context(), &ssm.DeleteParameterInput{Name: aws.String(name)})

	if _, err := client.PutParameter(t.Context(), &ssm.PutParameterInput{
		Name: aws.String(name), Value: aws.String(value), Type: ssmtypes.ParameterTypeString,
	}); err != nil {
		t.Fatalf("failed to put parameter: %v", err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteParameter(context.Background(), &ssm.DeleteParameterInput{Name: aws.String(name)})
	})
}

// An image ID that names a Systems Manager parameter launches from the AMI the
// parameter holds.
func TestEC2_RunInstances_ImageAlias(t *testing.T) {
	client := newEC2Client(t)
	putTestImageParameter(t, "/it-lt/alias/ami", "ami-from-parameter")
	putTestImageParameter(t, "/it-lt/alias/text", "not-an-ami")

	// A second version, so that the first one is only read by its number.
	if _, err := newSSMClient(t).PutParameter(t.Context(), &ssm.PutParameterInput{
		Name: aws.String("/it-lt/alias/ami"), Value: aws.String("ami-newer"), Overwrite: aws.Bool(true),
	}); err != nil {
		t.Fatalf("failed to overwrite parameter: %v", err)
	}

	createTestLaunchTemplate(t, client, &ec2.CreateLaunchTemplateInput{
		LaunchTemplateName: aws.String("it-lt-alias"),
		LaunchTemplateData: &types.RequestLaunchTemplateData{ImageId: aws.String("resolve:ssm:/it-lt/alias/ami")},
	})

	fromTemplate := launchedImage(t, client, &ec2.RunInstancesInput{
		LaunchTemplate: &types.LaunchTemplateSpecification{LaunchTemplateName: aws.String("it-lt-alias")},
	})
	byVersion := launchedImage(t, client, &ec2.RunInstancesInput{
		ImageId: aws.String("resolve:ssm:/it-lt/alias/ami:1"),
	})

	refused := map[string]ec2APIError{}

	for _, image := range []string{
		"resolve:ssm:/it-lt/alias/missing",
		"resolve:ssm:/it-lt/alias/ami:3",
		"resolve:ssm:/it-lt/alias/text",
		"resolve:ssm:arn:aws:ssm:us-east-1:000000000000:parameter/it-lt/alias/ami",
	} {
		_, err := client.RunInstances(t.Context(), &ec2.RunInstancesInput{
			ImageId: aws.String(image), MinCount: aws.Int32(1), MaxCount: aws.Int32(1),
		})
		refused[image] = asEC2APIError(t, err)
	}

	golden.New(t).Assert(t.Name()+"_images", struct {
		FromTemplate string
		ByVersion    string
		Refused      map[string]ec2APIError
	}{
		FromTemplate: fromTemplate,
		ByVersion:    byVersion,
		Refused:      refused,
	})
}

// A repeated client token answers with the launch from the template, and the
// same token with other parameters is refused.
func TestEC2_RunInstances_LaunchTemplateClientToken(t *testing.T) {
	client := newEC2Client(t)

	createTestLaunchTemplate(t, client, &ec2.CreateLaunchTemplateInput{
		LaunchTemplateName: aws.String("it-lt-token"),
		LaunchTemplateData: &types.RequestLaunchTemplateData{ImageId: aws.String("ami-token")},
	})

	input := &ec2.RunInstancesInput{
		LaunchTemplate: &types.LaunchTemplateSpecification{LaunchTemplateName: aws.String("it-lt-token")},
		MinCount:       aws.Int32(1),
		MaxCount:       aws.Int32(1),
		ClientToken:    aws.String(uniqueName("it-lt-token")),
	}

	first, err := client.RunInstances(t.Context(), input)
	if err != nil {
		t.Fatalf("failed to run instances from the template: %v", err)
	}

	ids := instanceIDs(first.Instances)

	t.Cleanup(func() {
		_, _ = client.TerminateInstances(context.Background(), &ec2.TerminateInstancesInput{InstanceIds: ids})
	})

	retry, err := client.RunInstances(t.Context(), input)
	if err != nil {
		t.Fatalf("failed to repeat the launch: %v", err)
	}

	input.InstanceType = types.InstanceTypeM5Large
	_, err = client.RunInstances(t.Context(), input)

	golden.New(t).Assert(t.Name()+"_retry", struct {
		SameInstances   bool
		OtherParameters ec2APIError
	}{
		SameInstances:   slices.Equal(ids, instanceIDs(retry.Instances)),
		OtherParameters: asEC2APIError(t, err),
	})
}

// A template may state the default interface type and ask for no IPv6 address;
// other values ask for what kumo's instances cannot have.
func TestEC2_RunInstances_LaunchTemplateInterface(t *testing.T) {
	client := newEC2Client(t)

	refused := map[string]ec2APIError{}

	for name, spec := range map[string]types.LaunchTemplateInstanceNetworkInterfaceSpecificationRequest{
		"it-lt-if-ipv6": {Ipv6AddressCount: aws.Int32(1)},
		"it-lt-if-efa":  {InterfaceType: aws.String("efa")},
	} {
		createInterfaceTemplate(t, client, name, spec)

		_, err := client.RunInstances(t.Context(), &ec2.RunInstancesInput{
			LaunchTemplate: &types.LaunchTemplateSpecification{LaunchTemplateName: aws.String(name)},
			MinCount:       aws.Int32(1),
			MaxCount:       aws.Int32(1),
		})
		refused[name] = asEC2APIError(t, err)
	}

	createInterfaceTemplate(t, client, "it-lt-if-default", types.LaunchTemplateInstanceNetworkInterfaceSpecificationRequest{
		InterfaceType:    aws.String("interface"),
		Ipv6AddressCount: aws.Int32(0),
	})

	image := launchedImage(t, client, &ec2.RunInstancesInput{
		LaunchTemplate: &types.LaunchTemplateSpecification{LaunchTemplateName: aws.String("it-lt-if-default")},
	})

	golden.New(t).Assert(t.Name()+"_interfaces", struct {
		DefaultImage string
		Refused      map[string]ec2APIError
	}{image, refused})
}

func createInterfaceTemplate(
	t *testing.T, client *ec2.Client, name string,
	spec types.LaunchTemplateInstanceNetworkInterfaceSpecificationRequest,
) {
	t.Helper()

	spec.DeviceIndex = aws.Int32(0)

	createTestLaunchTemplate(t, client, &ec2.CreateLaunchTemplateInput{
		LaunchTemplateName: aws.String(name),
		LaunchTemplateData: &types.RequestLaunchTemplateData{
			ImageId:           aws.String("ami-interface"),
			NetworkInterfaces: []types.LaunchTemplateInstanceNetworkInterfaceSpecificationRequest{spec},
		},
	})
}

// launchedImage runs one instance and returns the image ID it reads back.
func launchedImage(t *testing.T, client *ec2.Client, input *ec2.RunInstancesInput) string {
	t.Helper()

	input.MinCount, input.MaxCount = aws.Int32(1), aws.Int32(1)

	out, err := client.RunInstances(t.Context(), input)
	if err != nil {
		t.Fatalf("failed to run instances: %v", err)
	}

	instanceID := aws.ToString(out.Instances[0].InstanceId)

	t.Cleanup(func() {
		_, _ = client.TerminateInstances(context.Background(), &ec2.TerminateInstancesInput{InstanceIds: []string{instanceID}})
	})

	return aws.ToString(describeTestInstance(t, client, instanceID).ImageId)
}

func TestEC2_LaunchTemplate_Tags(t *testing.T) {
	client := newEC2Client(t)
	ctx := t.Context()

	created := createTestLaunchTemplate(t, client, &ec2.CreateLaunchTemplateInput{
		LaunchTemplateName: aws.String("it-lt-tags"),
		LaunchTemplateData: &types.RequestLaunchTemplateData{ImageId: aws.String("ami-tags")},
	})
	id := aws.ToString(created.LaunchTemplate.LaunchTemplateId)

	if _, err := client.CreateTags(ctx, &ec2.CreateTagsInput{
		Resources: []string{id},
		Tags:      []types.Tag{{Key: aws.String("it-lt-tags"), Value: aws.String("added")}},
	}); err != nil {
		t.Fatalf("failed to tag the launch template: %v", err)
	}

	tags, err := client.DescribeTags(ctx, &ec2.DescribeTagsInput{
		Filters: []types.Filter{{Name: aws.String("resource-id"), Values: []string{id}}},
	})
	if err != nil {
		t.Fatalf("failed to describe tags: %v", err)
	}

	golden.New(t, golden.WithIgnoreFields("ResourceId", "ResultMetadata")).Assert(t.Name()+"_describe_tags", tags)

	byKey, err := client.DescribeLaunchTemplates(ctx, &ec2.DescribeLaunchTemplatesInput{
		Filters: []types.Filter{{Name: aws.String("tag-key"), Values: []string{"it-lt-tags"}}},
	})
	if err != nil {
		t.Fatalf("failed to describe launch templates by tag key: %v", err)
	}

	assertLaunchTemplate(t, "_by_tag_key", byKey)

	byValue, err := client.DescribeLaunchTemplates(ctx, &ec2.DescribeLaunchTemplatesInput{
		Filters: []types.Filter{
			{Name: aws.String("tag-value"), Values: []string{"added"}},
			{Name: aws.String("launch-template-name"), Values: []string{"it-lt-tags"}},
		},
	})
	if err != nil {
		t.Fatalf("failed to describe launch templates by tag value: %v", err)
	}

	assertLaunchTemplate(t, "_by_tag_value", byValue)
}

func TestEC2_LaunchTemplate_Errors(t *testing.T) {
	client := newEC2Client(t)
	ctx := t.Context()
	name := aws.String("it-lt-errors")
	data := &types.RequestLaunchTemplateData{ImageId: aws.String("ami-errors")}

	create := &ec2.CreateLaunchTemplateInput{
		LaunchTemplateName: name,
		ClientToken:        aws.String("it-lt-errors-token"),
		LaunchTemplateData: data,
	}
	created := createTestLaunchTemplate(t, client, create)
	id := aws.ToString(created.LaunchTemplate.LaunchTemplateId)

	// The same token and parameters return the template already created.
	again, err := client.CreateLaunchTemplate(ctx, create)
	if err != nil {
		t.Fatalf("failed to repeat the create: %v", err)
	}

	if got := aws.ToString(again.LaunchTemplate.LaunchTemplateId); got != id {
		t.Errorf("repeated create returned %s, want %s", got, id)
	}

	_, err = client.CreateLaunchTemplate(ctx, &ec2.CreateLaunchTemplateInput{
		LaunchTemplateName: name,
		ClientToken:        create.ClientToken,
		LaunchTemplateData: &types.RequestLaunchTemplateData{ImageId: aws.String("ami-other")},
	})
	assertLaunchTemplateError(t, "_token_mismatch", err, id)

	_, err = client.CreateLaunchTemplate(ctx, &ec2.CreateLaunchTemplateInput{LaunchTemplateName: name, LaunchTemplateData: data})
	assertLaunchTemplateError(t, "_name_taken", err, id)

	_, err = client.CreateLaunchTemplate(ctx, &ec2.CreateLaunchTemplateInput{
		LaunchTemplateName: aws.String("no spaces"), LaunchTemplateData: data,
	})
	assertLaunchTemplateError(t, "_malformed_name", err, id)

	_, err = client.CreateLaunchTemplate(ctx, &ec2.CreateLaunchTemplateInput{
		LaunchTemplateName: aws.String("it-lt-errors-empty"), LaunchTemplateData: &types.RequestLaunchTemplateData{},
	})
	assertLaunchTemplateError(t, "_no_data", err, id)

	_, err = client.CreateLaunchTemplate(ctx, &ec2.CreateLaunchTemplateInput{
		LaunchTemplateName: aws.String("it-lt-errors-tag"),
		LaunchTemplateData: data,
		TagSpecifications: []types.TagSpecification{{
			ResourceType: types.ResourceTypeInstance,
			Tags:         []types.Tag{{Key: aws.String("k"), Value: aws.String("v")}},
		}},
	})
	assertLaunchTemplateError(t, "_tag_resource_type", err, id)

	_, err = client.CreateLaunchTemplateVersion(ctx, &ec2.CreateLaunchTemplateVersionInput{
		LaunchTemplateName: name,
		LaunchTemplateData: &types.RequestLaunchTemplateData{UserData: aws.String("not base64")},
	})
	assertLaunchTemplateError(t, "_user_data", err, id)

	_, err = client.CreateLaunchTemplateVersion(ctx, &ec2.CreateLaunchTemplateVersionInput{
		LaunchTemplateName: name, SourceVersion: aws.String("7"), LaunchTemplateData: data,
	})
	assertLaunchTemplateError(t, "_source_version", err, id)

	_, err = client.CreateLaunchTemplateVersion(ctx, &ec2.CreateLaunchTemplateVersionInput{
		LaunchTemplateId: aws.String(id), LaunchTemplateName: name, LaunchTemplateData: data,
	})
	assertLaunchTemplateError(t, "_id_and_name", err, id)

	_, err = client.ModifyLaunchTemplate(ctx, &ec2.ModifyLaunchTemplateInput{
		LaunchTemplateName: name, DefaultVersion: aws.String("7"),
	})
	assertLaunchTemplateError(t, "_modify_missing_version", err, id)

	_, err = client.DescribeLaunchTemplates(ctx, &ec2.DescribeLaunchTemplatesInput{
		LaunchTemplateNames: []string{"it-lt-errors-absent"},
	})
	assertLaunchTemplateError(t, "_name_not_found", err, id)

	_, err = client.DescribeLaunchTemplates(ctx, &ec2.DescribeLaunchTemplatesInput{
		LaunchTemplateIds: []string{"lt-bad"},
	})
	assertLaunchTemplateError(t, "_malformed_id", err, id)

	_, err = client.DescribeLaunchTemplates(ctx, &ec2.DescribeLaunchTemplatesInput{
		Filters: []types.Filter{{Name: aws.String("image-id"), Values: []string{"ami-errors"}}},
	})
	assertLaunchTemplateError(t, "_unknown_filter", err, id)

	_, err = client.DescribeLaunchTemplateVersions(ctx, &ec2.DescribeLaunchTemplateVersionsInput{
		LaunchTemplateName: name, Versions: []string{"7"},
	})
	assertLaunchTemplateError(t, "_version_not_found", err, id)

	_, err = client.DescribeLaunchTemplateVersions(ctx, &ec2.DescribeLaunchTemplateVersionsInput{
		Versions: []string{"1"},
	})
	assertLaunchTemplateError(t, "_number_without_template", err, id)

	_, err = client.DeleteLaunchTemplate(ctx, &ec2.DeleteLaunchTemplateInput{
		LaunchTemplateId: aws.String("lt-00000000000000000"),
	})
	assertLaunchTemplateError(t, "_delete_absent", err, id)

	_, err = client.DeleteLaunchTemplateVersions(ctx, &ec2.DeleteLaunchTemplateVersionsInput{
		LaunchTemplateName: name, Versions: []string{"$Latest"},
	})
	assertLaunchTemplateError(t, "_delete_alias", err, id)

	for suffix, value := range map[string]float64{"_nan": math.NaN(), "_infinity": math.Inf(1)} {
		_, err = client.CreateLaunchTemplateVersion(ctx, &ec2.CreateLaunchTemplateVersionInput{
			LaunchTemplateName: name,
			LaunchTemplateData: &types.RequestLaunchTemplateData{
				InstanceRequirements: &types.InstanceRequirementsRequest{
					VCpuCount:        &types.VCpuCountRangeRequest{Min: aws.Int32(1)},
					MemoryMiB:        &types.MemoryMiBRequest{Min: aws.Int32(1)},
					MemoryGiBPerVCpu: &types.MemoryGiBPerVCpuRequest{Min: aws.Float64(value)},
				},
			},
		})
		assertLaunchTemplateError(t, suffix, err, id)
	}
}

// launchedFromTemplate is the part of an instance its launch template decides.
type launchedFromTemplate struct {
	ImageID      string
	InstanceType types.InstanceType
	KeyName      string
	Tags         map[string]string
}

func runFromTemplate(t *testing.T, client *ec2.Client, input *ec2.RunInstancesInput, templateID string) launchedFromTemplate {
	t.Helper()

	input.MinCount, input.MaxCount = aws.Int32(1), aws.Int32(1)

	out, err := client.RunInstances(t.Context(), input)
	if err != nil {
		t.Fatalf("failed to run instances from the template: %v", err)
	}

	instanceID := aws.ToString(out.Instances[0].InstanceId)

	t.Cleanup(func() {
		_, _ = client.TerminateInstances(context.Background(), &ec2.TerminateInstancesInput{InstanceIds: []string{instanceID}})
	})

	inst := describeTestInstance(t, client, instanceID)
	tags := make(map[string]string, len(inst.Tags))

	for _, tag := range inst.Tags {
		tags[aws.ToString(tag.Key)] = strings.ReplaceAll(aws.ToString(tag.Value), templateID, "LAUNCH_TEMPLATE_ID")
	}

	return launchedFromTemplate{
		ImageID:      aws.ToString(inst.ImageId),
		InstanceType: inst.InstanceType,
		KeyName:      aws.ToString(inst.KeyName),
		Tags:         tags,
	}
}

func TestEC2_RunInstances_LaunchTemplate(t *testing.T) {
	client := newEC2Client(t)
	ctx := t.Context()
	name := aws.String("it-lt-run")

	created := createTestLaunchTemplate(t, client, &ec2.CreateLaunchTemplateInput{
		LaunchTemplateName: name,
		LaunchTemplateData: &types.RequestLaunchTemplateData{
			ImageId:      aws.String("ami-template"),
			InstanceType: types.InstanceTypeT3Micro,
			KeyName:      aws.String("template-key"),
			TagSpecifications: []types.LaunchTemplateTagSpecificationRequest{{
				ResourceType: types.ResourceTypeInstance,
				Tags: []types.Tag{
					{Key: aws.String("Owner"), Value: aws.String("template")},
					{Key: aws.String("Env"), Value: aws.String("test")},
				},
			}},
		},
	})
	id := aws.ToString(created.LaunchTemplate.LaunchTemplateId)

	createTestLaunchTemplateVersion(t, client, &ec2.CreateLaunchTemplateVersionInput{
		LaunchTemplateName: name,
		LaunchTemplateData: &types.RequestLaunchTemplateData{InstanceType: types.InstanceTypeT3Large},
	})

	golden.New(t).Assert(t.Name()+"_default_version", runFromTemplate(t, client, &ec2.RunInstancesInput{
		LaunchTemplate: &types.LaunchTemplateSpecification{LaunchTemplateName: name},
	}, id))

	golden.New(t).Assert(t.Name()+"_request_wins", runFromTemplate(t, client, &ec2.RunInstancesInput{
		LaunchTemplate: &types.LaunchTemplateSpecification{LaunchTemplateId: aws.String(id), Version: aws.String("1")},
		InstanceType:   types.InstanceTypeT3Small,
		TagSpecifications: []types.TagSpecification{{
			ResourceType: types.ResourceTypeInstance,
			Tags:         []types.Tag{{Key: aws.String("Owner"), Value: aws.String("request")}},
		}},
	}, id))

	_, err := client.RunInstances(ctx, &ec2.RunInstancesInput{
		LaunchTemplate: &types.LaunchTemplateSpecification{LaunchTemplateName: name, Version: aws.String("$Latest")},
		MinCount:       aws.Int32(1),
		MaxCount:       aws.Int32(1),
	})
	assertLaunchTemplateError(t, "_no_image", err, id)

	golden.New(t).Assert(t.Name()+"_latest_with_image", runFromTemplate(t, client, &ec2.RunInstancesInput{
		LaunchTemplate: &types.LaunchTemplateSpecification{LaunchTemplateName: name, Version: aws.String("$Latest")},
		ImageId:        aws.String("ami-request"),
	}, id))

	_, err = client.RunInstances(ctx, &ec2.RunInstancesInput{
		LaunchTemplate: &types.LaunchTemplateSpecification{LaunchTemplateName: name, Version: aws.String("9")},
		MinCount:       aws.Int32(1),
		MaxCount:       aws.Int32(1),
	})
	assertLaunchTemplateError(t, "_version_not_found", err, id)

	_, err = client.RunInstances(ctx, &ec2.RunInstancesInput{
		LaunchTemplate: &types.LaunchTemplateSpecification{LaunchTemplateName: aws.String("it-lt-run-absent")},
		MinCount:       aws.Int32(1),
		MaxCount:       aws.Int32(1),
	})
	assertLaunchTemplateError(t, "_not_found", err, id)
}

// Where an instance is launched comes from the request as well as from the
// template.
func TestEC2_RunInstances_LaunchTemplateNetwork(t *testing.T) {
	client := newEC2Client(t)
	subnetID := createTestSubnet(t, client, "10.176.0.0/16", "10.176.1.0/24")

	group, err := client.CreateSecurityGroup(t.Context(), &ec2.CreateSecurityGroupInput{
		GroupName: aws.String("it-lt-network"), Description: aws.String("launch template"),
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteSecurityGroup(context.Background(), &ec2.DeleteSecurityGroupInput{GroupId: group.GroupId})
	})

	for name, data := range map[string]*types.RequestLaunchTemplateData{
		"it-lt-by-name": {SecurityGroups: []string{"it-lt-network"}},
		"it-lt-by-id":   {SecurityGroupIds: []string{aws.ToString(group.GroupId)}},
	} {
		data.ImageId = aws.String("ami-12345678")
		data.Placement = &types.LaunchTemplatePlacementRequest{AvailabilityZone: aws.String(testOtherZone)}
		createTestLaunchTemplate(t, client, &ec2.CreateLaunchTemplateInput{
			LaunchTemplateName: aws.String(name), LaunchTemplateData: data,
		})

		launched := runLaunchInstance(t, client, &ec2.RunInstancesInput{
			LaunchTemplate: &types.LaunchTemplateSpecification{LaunchTemplateName: aws.String(name)},
		}).Instances[0]

		if len(launched.SecurityGroups) != 1 || aws.ToString(launched.SecurityGroups[0].GroupId) != aws.ToString(group.GroupId) ||
			aws.ToString(launched.Placement.AvailabilityZone) != testOtherZone {
			t.Errorf("%s: groups, zone = %+v, %q, want the template's", name,
				launched.SecurityGroups, aws.ToString(launched.Placement.AvailabilityZone))
		}
	}

	createTestLaunchTemplate(t, client, &ec2.CreateLaunchTemplateInput{
		LaunchTemplateName: aws.String("it-lt-in-subnet"),
		LaunchTemplateData: &types.RequestLaunchTemplateData{ImageId: aws.String("ami-12345678")},
	})

	placed := runLaunchInstance(t, client, &ec2.RunInstancesInput{
		LaunchTemplate:   &types.LaunchTemplateSpecification{LaunchTemplateName: aws.String("it-lt-in-subnet")},
		SubnetId:         aws.String(subnetID),
		PrivateIpAddress: aws.String("10.176.1.20"),
	}).Instances[0]

	if aws.ToString(placed.SubnetId) != subnetID || aws.ToString(placed.PrivateIpAddress) != "10.176.1.20" {
		t.Errorf("subnet, address = %q, %q, want the request's", aws.ToString(placed.SubnetId), aws.ToString(placed.PrivateIpAddress))
	}

	testLaunchTemplateOverrides(t, client, subnetID)
}

// testLaunchTemplateOverrides checks that a request replaces the groups and the
// profile of a template, and adds to its interfaces and volumes.
func testLaunchTemplateOverrides(t *testing.T, client *ec2.Client, subnetID string) {
	t.Helper()

	other, err := client.CreateSecurityGroup(t.Context(), &ec2.CreateSecurityGroupInput{
		GroupName: aws.String("it-lt-override"), Description: aws.String("launch template"),
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteSecurityGroup(context.Background(), &ec2.DeleteSecurityGroupInput{GroupId: other.GroupId})
	})

	createTestLaunchTemplate(t, client, &ec2.CreateLaunchTemplateInput{
		LaunchTemplateName: aws.String("it-lt-override"),
		LaunchTemplateData: &types.RequestLaunchTemplateData{
			ImageId: aws.String("ami-12345678"),
			// The request names its group and profile the other way, and
			// replaces these all the same.
			SecurityGroups: []string{"it-lt-network"},
			IamInstanceProfile: &types.LaunchTemplateIamInstanceProfileSpecificationRequest{
				Arn: aws.String("arn:aws:iam::000000000000:instance-profile/template-profile"),
			},
			BlockDeviceMappings: []types.LaunchTemplateBlockDeviceMappingRequest{{
				DeviceName: aws.String("/dev/xvda"),
				Ebs:        &types.LaunchTemplateEbsBlockDeviceRequest{VolumeSize: aws.Int32(20)},
			}},
		},
	})

	replaced := runLaunchInstance(t, client, &ec2.RunInstancesInput{
		LaunchTemplate:     &types.LaunchTemplateSpecification{LaunchTemplateName: aws.String("it-lt-override")},
		SecurityGroupIds:   []string{aws.ToString(other.GroupId)},
		IamInstanceProfile: &types.IamInstanceProfileSpecification{Name: aws.String("request-profile")},
		BlockDeviceMappings: []types.BlockDeviceMapping{{
			DeviceName: aws.String("/dev/xvda"),
			Ebs:        &types.EbsBlockDevice{DeleteOnTermination: aws.Bool(true)},
		}},
	}).Instances[0]

	volumes, err := client.DescribeVolumes(t.Context(), &ec2.DescribeVolumesInput{
		Filters: []types.Filter{filter("attachment.instance-id", aws.ToString(replaced.InstanceId))},
	})
	if err != nil {
		t.Fatal(err)
	}

	if len(replaced.SecurityGroups) != 1 || aws.ToString(replaced.SecurityGroups[0].GroupId) != aws.ToString(other.GroupId) ||
		!strings.HasSuffix(aws.ToString(replaced.IamInstanceProfile.Arn), "/request-profile") ||
		len(volumes.Volumes) != 1 || aws.ToInt32(volumes.Volumes[0].Size) != 20 {
		t.Errorf("groups, profile, volumes = %+v, %+v, %+v, want the request's on the template's 20 GiB",
			replaced.SecurityGroups, replaced.IamInstanceProfile, volumes.Volumes)
	}

	createTestLaunchTemplate(t, client, &ec2.CreateLaunchTemplateInput{
		LaunchTemplateName: aws.String("it-lt-interface"),
		LaunchTemplateData: &types.RequestLaunchTemplateData{
			ImageId: aws.String("ami-12345678"),
			// The first interface needs no device index.
			NetworkInterfaces: []types.LaunchTemplateInstanceNetworkInterfaceSpecificationRequest{{
				SubnetId: aws.String(subnetID),
			}},
		},
	})

	merged := runLaunchInstance(t, client, &ec2.RunInstancesInput{
		LaunchTemplate: &types.LaunchTemplateSpecification{LaunchTemplateName: aws.String("it-lt-interface")},
		NetworkInterfaces: []types.InstanceNetworkInterfaceSpecification{{
			DeviceIndex: aws.Int32(0), PrivateIpAddress: aws.String("10.176.1.30"),
		}},
	}).Instances[0]

	if aws.ToString(merged.SubnetId) != subnetID || aws.ToString(merged.PrivateIpAddress) != "10.176.1.30" {
		t.Errorf("subnet, address = %q, %q, want the template's subnet and the request's address",
			aws.ToString(merged.SubnetId), aws.ToString(merged.PrivateIpAddress))
	}
}

func TestEC2_GetLaunchTemplateData(t *testing.T) {
	client := newEC2Client(t)
	ctx := t.Context()

	out, err := client.RunInstances(ctx, &ec2.RunInstancesInput{
		ImageId:               aws.String("ami-get-data"),
		InstanceType:          types.InstanceTypeT3Micro,
		KeyName:               aws.String("key"),
		DisableApiTermination: aws.Bool(false),
		Monitoring:            &types.RunInstancesMonitoringEnabled{Enabled: aws.Bool(true)},
		MinCount:              aws.Int32(1),
		MaxCount:              aws.Int32(1),
	})
	if err != nil {
		t.Fatalf("failed to run instances: %v", err)
	}

	instanceID := aws.ToString(out.Instances[0].InstanceId)

	t.Cleanup(func() {
		_, _ = client.TerminateInstances(context.Background(), &ec2.TerminateInstancesInput{InstanceIds: []string{instanceID}})
	})

	data, err := client.GetLaunchTemplateData(ctx, &ec2.GetLaunchTemplateDataInput{InstanceId: aws.String(instanceID)})
	if err != nil {
		t.Fatalf("failed to get launch template data: %v", err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name(), data)

	_, err = client.GetLaunchTemplateData(ctx, &ec2.GetLaunchTemplateDataInput{
		InstanceId: aws.String("i-00000000000000000"),
	})
	golden.New(t).Assert(t.Name()+"_not_found", asEC2APIError(t, err))
}
