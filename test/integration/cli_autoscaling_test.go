//go:build integration

package integration

import (
	"context"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/autoscaling"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	"github.com/sivchari/golden"
)

// cliASGIgnore names the fields of the CLI output that change with every run.
var cliASGIgnore = []string{
	"ActivityId", "AutoScalingGroupARN", "CreatedTime", "EndTime", "InstanceId", "LaunchConfigurationARN",
	"PolicyARN", "StartTime", "Description", "ResultMetadata",
}

var cliASGCausePattern = regexp.MustCompile(`"Cause": ?"[^"]*"`)

func TestCLI_AutoScaling_GroupLifecycle(t *testing.T) {
	name := "asg-cli-group"

	t.Cleanup(func() {
		client := newAutoScalingClient(t)
		_, _ = client.DeleteAutoScalingGroup(context.Background(), &autoscaling.DeleteAutoScalingGroupInput{
			AutoScalingGroupName: aws.String(name),
			ForceDelete:          aws.Bool(true),
		})
		_, _ = client.DeleteLaunchConfiguration(context.Background(), &autoscaling.DeleteLaunchConfigurationInput{
			LaunchConfigurationName: aws.String(name),
		})
	})

	assert := func(step string, out []byte) {
		t.Helper()

		out = cliASGCausePattern.ReplaceAllFunc(out, func(cause []byte) []byte { return []byte(stableCause(string(cause))) })
		golden.New(t, golden.WithIgnoreFields(cliASGIgnore...)).Assert(t.Name()+"_"+step, out)
	}

	assert("createLaunchConfiguration", runCLI(t, "autoscaling", "create-launch-configuration",
		"--launch-configuration-name", name, "--image-id", "ami-12345678", "--instance-type", "t3.micro"))
	assert("create", runCLI(t, "autoscaling", "create-auto-scaling-group",
		"--auto-scaling-group-name", name, "--launch-configuration-name", name,
		"--min-size", "1", "--max-size", "3", "--availability-zones", "us-east-1a"))
	assert("setDesiredCapacity", runCLI(t, "autoscaling", "set-desired-capacity",
		"--auto-scaling-group-name", name, "--desired-capacity", "2"))
	assert("describe", runCLI(t, "autoscaling", "describe-auto-scaling-groups",
		"--auto-scaling-group-names", name))
	assert("putScalingPolicy", runCLI(t, "autoscaling", "put-scaling-policy",
		"--auto-scaling-group-name", name, "--policy-name", "out",
		"--adjustment-type", "ChangeInCapacity", "--scaling-adjustment", "1"))
	assert("executePolicy", runCLI(t, "autoscaling", "execute-policy",
		"--auto-scaling-group-name", name, "--policy-name", "out"))
	assert("activities", runCLI(t, "autoscaling", "describe-scaling-activities",
		"--auto-scaling-group-name", name))
	assert("delete", runCLI(t, "autoscaling", "delete-auto-scaling-group",
		"--auto-scaling-group-name", name, "--force-delete"))
	assert("deleteLaunchConfiguration", runCLI(t, "autoscaling", "delete-launch-configuration",
		"--launch-configuration-name", name))
}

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

		ignore := append(slices.Clone(cliASGIgnore), "LaunchTemplateId")
		golden.New(t, golden.WithIgnoreFields(ignore...)).Assert(t.Name()+"_"+step, out)
	}

	runCLI(t, "ec2", "create-launch-template", "--launch-template-name", name,
		"--launch-template-data", `{"ImageId":"ami-12345678","InstanceType":"t3.micro"}`)
	assert("create", runCLI(t, "autoscaling", "create-auto-scaling-group",
		"--auto-scaling-group-name", name, "--launch-template", "LaunchTemplateName="+name+",Version=$Latest",
		"--min-size", "1", "--max-size", "3", "--availability-zones", "us-east-1a"))
	assert("describe", runCLI(t, "autoscaling", "describe-auto-scaling-groups", "--auto-scaling-group-names", name))
	assert("mixed", runCLI(t, "autoscaling", "update-auto-scaling-group", "--auto-scaling-group-name", name,
		"--mixed-instances-policy", `{"LaunchTemplate":{"LaunchTemplateSpecification":{"LaunchTemplateName":"`+name+`"},`+
			`"Overrides":[{"InstanceType":"t3.small"}]}}`))
	assert("describeMixed", runCLI(t, "autoscaling", "describe-auto-scaling-groups", "--auto-scaling-group-names", name))
}

func TestCLI_AutoScaling_InstanceRefresh(t *testing.T) {
	const name = "asg-cli-refresh"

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

		ignore := append(slices.Clone(cliASGIgnore), "LaunchTemplateId", "InstanceRefreshId")
		golden.New(t, golden.WithIgnoreFields(ignore...)).Assert(t.Name()+"_"+step, out)
	}

	runCLI(t, "ec2", "create-launch-template", "--launch-template-name", name,
		"--launch-template-data", `{"ImageId":"ami-12345678","InstanceType":"t3.micro"}`)
	runCLI(t, "autoscaling", "create-auto-scaling-group",
		"--auto-scaling-group-name", name, "--launch-template", "LaunchTemplateName="+name+",Version=$Latest",
		"--min-size", "1", "--max-size", "3", "--availability-zones", "us-east-1a")

	assert("start", runCLI(t, "autoscaling", "start-instance-refresh", "--auto-scaling-group-name", name,
		"--preferences", `{"MinHealthyPercentage":0,"InstanceWarmup":0}`))
	assert("describe", runCLI(t, "autoscaling", "describe-instance-refreshes", "--auto-scaling-group-name", name))

	_, stderr, err := runCLIExpectError(t, "autoscaling", "cancel-instance-refresh", "--auto-scaling-group-name", name)
	if err == nil || !strings.Contains(string(stderr), "ActiveInstanceRefreshNotFound") {
		t.Errorf("cancel without a refresh: err = %v, stderr = %q, want ActiveInstanceRefreshNotFound", err, stderr)
	}

	// A hook holds the replacement, so only a cancel that does not wait for it
	// ends the refresh at once.
	runCLI(t, "autoscaling", "put-lifecycle-hook", "--auto-scaling-group-name", name,
		"--lifecycle-hook-name", "hold", "--lifecycle-transition", "autoscaling:EC2_INSTANCE_LAUNCHING")
	runCLI(t, "autoscaling", "start-instance-refresh", "--auto-scaling-group-name", name,
		"--preferences", `{"MinHealthyPercentage":0,"InstanceWarmup":0}`)
	assert("cancel", runCLI(t, "autoscaling", "cancel-instance-refresh", "--auto-scaling-group-name", name,
		"--wait-for-transitioning-instances=false"))
	assert("cancelled", runCLI(t, "autoscaling", "describe-instance-refreshes", "--auto-scaling-group-name", name))
}

func TestCLI_AutoScaling_UnknownGroup(t *testing.T) {
	_, stderr, err := runCLIExpectError(t, "autoscaling", "set-desired-capacity",
		"--auto-scaling-group-name", "asg-cli-missing", "--desired-capacity", "1")
	if err == nil {
		t.Fatalf("set-desired-capacity on an unknown group succeeded: %s", stderr)
	}

	if !strings.Contains(string(stderr), "ValidationError") {
		t.Errorf("stderr = %q, want ValidationError", stderr)
	}
}
