//go:build integration

package integration

import (
	"context"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	"github.com/sivchari/golden"
)

func TestCLI_EC2_LaunchTemplate(t *testing.T) {
	const name = "cli-lt"

	client := newEC2Client(t)

	t.Cleanup(func() {
		_, _ = client.DeleteLaunchTemplate(context.Background(), &ec2.DeleteLaunchTemplateInput{
			LaunchTemplateName: aws.String(name),
		})
	})

	assertCLILaunchTemplate(t, "_create", "create-launch-template", "--launch-template-name", name,
		"--launch-template-data", `{"ImageId":"ami-cli","InstanceType":"t3.micro"}`)
	assertCLILaunchTemplate(t, "_create_version", "create-launch-template-version", "--launch-template-name", name,
		"--source-version", "1", "--launch-template-data", `{"KeyName":"key"}`)
	assertCLILaunchTemplate(t, "_modify", "modify-launch-template", "--launch-template-name", name,
		"--default-version", "2")
	assertCLILaunchTemplate(t, "_describe", "describe-launch-templates", "--launch-template-names", name)
	assertCLILaunchTemplate(t, "_describe_versions", "describe-launch-template-versions", "--launch-template-name", name,
		"--versions", "$Default")
	assertCLILaunchTemplate(t, "_delete_versions", "delete-launch-template-versions", "--launch-template-name", name,
		"--versions", "1")
	assertCLILaunchTemplate(t, "_delete", "delete-launch-template", "--launch-template-name", name)
}

// assertCLILaunchTemplate runs an ec2 command and compares its output with a
// golden file.
func assertCLILaunchTemplate(t *testing.T, suffix string, args ...string) {
	t.Helper()

	out := runCLI(t, append([]string{"ec2"}, args...)...)
	golden.New(t, golden.WithIgnoreFields("LaunchTemplateId", "CreateTime", "ResultMetadata")).Assert(t.Name()+suffix, out)
}

func TestCLI_EC2_GetLaunchTemplateData(t *testing.T) {
	client := newEC2Client(t)
	id := runTestInstance(t, client)

	out := runCLI(t, "ec2", "get-launch-template-data", "--instance-id", id)
	golden.New(t, golden.WithIgnoreFields("AvailabilityZone", "ResultMetadata")).Assert(t.Name(), out)
}
