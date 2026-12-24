//go:build integration

package integration

import (
	"context"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	"github.com/aws/aws-sdk-go-v2/service/ec2/types"
	"github.com/aws/aws-sdk-go-v2/service/ssm"
	ssmtypes "github.com/aws/aws-sdk-go-v2/service/ssm/types"
	"github.com/sivchari/golden"
)

const (
	amazonLinuxPublicParameter = "/aws/service/ami-amazon-linux-latest/"
	ubuntuPublicParameter      = "/aws/service/canonical/ubuntu/server/"
	// Its kernel is not the catalog's, so kumo does not answer it.
	defaultKernelParameter = amazonLinuxPublicParameter + "al2023-ami-kernel-default-x86_64"
)

// catalogPublicParameters are the public parameters kumo answers: every one
// that names an image of the catalog.
var catalogPublicParameters = []string{
	amazonLinuxPublicParameter + "al2023-ami-kernel-6.1-x86_64",
	amazonLinuxPublicParameter + "al2023-ami-kernel-6.1-arm64",
	amazonLinuxPublicParameter + "amzn2-ami-kernel-5.10-hvm-x86_64-gp2",
	amazonLinuxPublicParameter + "amzn2-ami-kernel-default-hvm-x86_64-gp2",
	ubuntuPublicParameter + "24.04/stable/current/amd64/hvm/ebs-gp3/ami-id",
	ubuntuPublicParameter + "noble/stable/current/amd64/hvm/ebs-gp3/ami-id",
	ubuntuPublicParameter + "24.04/stable/current/arm64/hvm/ebs-gp3/ami-id",
	ubuntuPublicParameter + "noble/stable/current/arm64/hvm/ebs-gp3/ami-id",
	ubuntuPublicParameter + "22.04/stable/current/amd64/hvm/ebs-gp2/ami-id",
	ubuntuPublicParameter + "jammy/stable/current/amd64/hvm/ebs-gp2/ami-id",
	ubuntuPublicParameter + "22.04/stable/current/arm64/hvm/ebs-gp2/ami-id",
	ubuntuPublicParameter + "jammy/stable/current/arm64/hvm/ebs-gp2/ami-id",
}

func TestSSM_PublicImageParameters(t *testing.T) {
	client := newSSMClient(t)
	ctx := t.Context()
	name := aws.String(catalogPublicParameters[0])

	one, err := client.GetParameter(ctx, &ssm.GetParameterInput{Name: name})
	if err != nil {
		t.Fatalf("failed to get the public parameter: %v", err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_get", one)

	// GetParameters takes at most ten names.
	values := map[string]string{}

	for _, names := range [][]string{catalogPublicParameters[:10], catalogPublicParameters[10:]} {
		out, err := client.GetParameters(ctx, &ssm.GetParametersInput{Names: names})
		if err != nil {
			t.Fatalf("failed to get the public parameters: %v", err)
		}

		for _, p := range out.Parameters {
			values[aws.ToString(p.Name)] = aws.ToString(p.Value)
		}
	}

	golden.New(t).Assert(t.Name()+"_values", values)

	unknown, err := client.GetParameters(ctx, &ssm.GetParametersInput{Names: []string{defaultKernelParameter}})
	if err != nil {
		t.Fatalf("failed to get an unknown public parameter: %v", err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_unknown", unknown)

	// Nothing is stored under the name, so there is nothing to delete.
	_, deleteErr := client.DeleteParameter(ctx, &ssm.DeleteParameterInput{Name: name})

	deleted, err := client.DeleteParameters(ctx, &ssm.DeleteParametersInput{Names: []string{*name}})
	if err != nil {
		t.Fatalf("failed to delete parameters: %v", err)
	}

	listed, err := client.DescribeParameters(ctx, &ssm.DescribeParametersInput{
		ParameterFilters: []ssmtypes.ParameterStringFilter{{
			Key: aws.String("Name"), Option: aws.String("BeginsWith"), Values: []string{amazonLinuxPublicParameter},
		}},
	})
	if err != nil {
		t.Fatalf("failed to describe parameters: %v", err)
	}

	golden.New(t).Assert(t.Name()+"_builtin", struct {
		Delete  ec2APIError
		Invalid []string
		Listed  int
	}{
		Delete:  asEC2APIError(t, deleteErr),
		Invalid: deleted.InvalidParameters,
		Listed:  len(listed.Parameters),
	})
}

// A parameter stored under a public name takes the built-in one's place until
// it is deleted.
func TestSSM_PublicImageParameters_Stored(t *testing.T) {
	client := newSSMClient(t)
	ec2Client := newEC2Client(t)
	ctx := t.Context()
	name := aws.String(ubuntuPublicParameter + "jammy/stable/current/arm64/hvm/ebs-gp2/ami-id")
	remove := &ssm.DeleteParameterInput{Name: name}
	put := &ssm.PutParameterInput{Name: name, Value: aws.String("ami-stored"), Type: ssmtypes.ParameterTypeString}

	_, _ = client.DeleteParameter(ctx, remove)

	t.Cleanup(func() {
		_, _ = client.DeleteParameter(context.Background(), remove)
	})

	// answers reports what each way of reading the name gives.
	answers := func() publicParameterAnswers {
		one, err := client.GetParameter(ctx, &ssm.GetParameterInput{Name: name})
		if err != nil {
			t.Fatalf("failed to get the parameter: %v", err)
		}

		many, err := client.GetParameters(ctx, &ssm.GetParametersInput{Names: []string{*name}})
		if err != nil || len(many.Parameters) != 1 {
			t.Fatalf("failed to get the parameters: %v", err)
		}

		return publicParameterAnswers{
			GetParameter:  aws.ToString(one.Parameter.Value),
			GetParameters: aws.ToString(many.Parameters[0].Value),
			Version:       one.Parameter.Version,
			Launched: launchedImage(t, ec2Client, &ec2.RunInstancesInput{
				ImageId: aws.String("resolve:ssm:" + *name),
			}),
		}
	}

	created, err := client.PutParameter(ctx, put)
	if err != nil {
		t.Fatalf("failed to put the parameter: %v", err)
	}

	stored := answers()
	_, putErr := client.PutParameter(ctx, put)

	if _, err := client.DeleteParameter(ctx, remove); err != nil {
		t.Fatalf("failed to delete the parameter: %v", err)
	}

	golden.New(t).Assert(t.Name()+"_order", struct {
		CreatedVersion int64
		Stored         publicParameterAnswers
		PutAgain       ec2APIError
		AfterDelete    publicParameterAnswers
	}{
		CreatedVersion: created.Version,
		Stored:         stored,
		PutAgain:       asEC2APIError(t, putErr),
		AfterDelete:    answers(),
	})
}

type publicParameterAnswers struct {
	GetParameter  string
	GetParameters string
	Version       int64
	Launched      string
}

// A public parameter that names a catalog image launches it. Any other public
// parameter launches as the text given, rather than failing.
func TestEC2_RunInstances_PublicImageParameter(t *testing.T) {
	client := newEC2Client(t)
	catalog := "resolve:ssm:" + catalogPublicParameters[0]

	createTestLaunchTemplate(t, client, &ec2.CreateLaunchTemplateInput{
		LaunchTemplateName: aws.String("it-lt-public"),
		LaunchTemplateData: &types.RequestLaunchTemplateData{ImageId: aws.String(catalog)},
	})

	launched := map[string]string{}

	for _, image := range []string{
		catalog,
		catalog + ":1",
		"resolve:ssm:arn:aws:ssm:us-east-1::parameter" + catalogPublicParameters[0],
		catalog + ":69",
		"resolve:ssm:" + defaultKernelParameter,
		"resolve:ssm:/aws/service/ecs/optimized-ami/amazon-linux-2023/recommended/image_id",
		"resolve:ssm:/aws/service/ami-windows-latest/Windows_Server-2022-English-Full-Base",
		"resolve:ssm:arn:aws:ssm:us-east-1::parameter" + defaultKernelParameter,
	} {
		launched[image] = launchedImage(t, client, &ec2.RunInstancesInput{ImageId: aws.String(image)})
	}

	golden.New(t).Assert(t.Name()+"_images", struct {
		FromTemplate string
		Launched     map[string]string
	}{
		FromTemplate: launchedImage(t, client, &ec2.RunInstancesInput{
			LaunchTemplate: &types.LaunchTemplateSpecification{LaunchTemplateName: aws.String("it-lt-public")},
		}),
		Launched: launched,
	})
}
