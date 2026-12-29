//go:build integration

package integration

import (
	"context"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/autoscaling"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	"github.com/sivchari/golden"
)

// cliASGIgnore names the fields of the CLI output that change with every run.
var cliASGIgnore = []string{
	"AutoScalingGroupARN", "CreatedTime", "InstanceId", "LaunchTemplateId", "ResultMetadata",
}

// The CLI sends the structured flags of Auto Scaling, both as shorthand and as
// JSON.
func TestCLI_AutoScaling_LaunchTemplate(t *testing.T) {
	const name = "asg-cli-lt"

	t.Cleanup(func() {
		_, _ = newAutoScalingClient(t).DeleteAutoScalingGroup(context.Background(), &autoscaling.DeleteAutoScalingGroupInput{
			AutoScalingGroupName: aws.String(name),
			ForceDelete:          aws.Bool(true),
		})
		_, _ = newEC2Client(t).DeleteLaunchTemplate(context.Background(), &ec2.DeleteLaunchTemplateInput{
			LaunchTemplateName: aws.String(name),
		})
	})

	assert := func(step string, out []byte) {
		t.Helper()
		golden.New(t, golden.WithIgnoreFields(cliASGIgnore...)).Assert(t.Name()+"_"+step, out)
	}

	runCLI(t, "ec2", "create-launch-template", "--launch-template-name", name,
		"--launch-template-data", `{"ImageId":"ami-12345678","InstanceType":"t3.micro"}`)
	runCLI(t, "autoscaling", "create-auto-scaling-group",
		"--auto-scaling-group-name", name, "--launch-template", "LaunchTemplateName="+name+",Version=$Latest",
		"--min-size", "1", "--max-size", "3", "--availability-zones", "us-east-1a")
	assert("describe", runCLI(t, "autoscaling", "describe-auto-scaling-groups", "--auto-scaling-group-names", name))
	runCLI(t, "autoscaling", "update-auto-scaling-group", "--auto-scaling-group-name", name,
		"--mixed-instances-policy", `{"LaunchTemplate":{"LaunchTemplateSpecification":{"LaunchTemplateName":"`+name+`"},`+
			`"Overrides":[{"InstanceType":"t3.small"}]}}`)
	assert("describeMixed", runCLI(t, "autoscaling", "describe-auto-scaling-groups", "--auto-scaling-group-names", name))
}
