//go:build integration

package integration

import (
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ecr"
	"github.com/sivchari/golden"
)

// A script tags a repository and logs docker in with these commands.
func TestCLI_ECR_TagsAndLogin(t *testing.T) {
	client := newECRClient(t)
	name := createECRRepository(t, client, uniqueName("test-cli-tags"))

	out, err := client.DescribeRepositories(t.Context(), &ecr.DescribeRepositoriesInput{
		RepositoryNames: []string{name},
	})
	if err != nil {
		t.Fatal(err)
	}

	arn := aws.ToString(out.Repositories[0].RepositoryArn)

	runCLI(t, "ecr", "tag-resource", "--resource-arn", arn, "--tags", "Key=env,Value=dev")
	runCLI(t, "ecr", "tag-resource", "--resource-arn", arn, "--tags", "Key=owner,Value=a")
	runCLI(t, "ecr", "untag-resource", "--resource-arn", arn, "--tag-keys", "env")

	listed := runCLI(t, "ecr", "list-tags-for-resource", "--resource-arn", arn)
	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name(), listed)

	if password := strings.TrimSpace(string(runCLI(t, "ecr", "get-login-password"))); password != "password" {
		t.Errorf("get-login-password = %q, want the password of the authorization token", password)
	}
}

// A boolean inside a structured flag reaches the server as one.
func TestCLI_ECR_PutImageScanningConfiguration(t *testing.T) {
	name := createECRRepository(t, newECRClient(t), uniqueName("test-cli-scanning"))

	out := runCLI(t, "ecr", "put-image-scanning-configuration", "--repository-name", name,
		"--image-scanning-configuration", "scanOnPush=true")
	golden.New(t, golden.WithIgnoreFields("RepositoryName", "ResultMetadata")).Assert(t.Name(), out)
}

// One round trip shows that the generated ECR commands are part of the CLI and
// parse their structured flags.
func TestCLI_ECR_DescribeImages(t *testing.T) {
	repo := newDescribedImages(t, newECRClient(t))

	out := runCLI(t, "ecr", "describe-images", "--repository-name", repo.repository,
		"--image-ids", "imageTag=v1", "--filter", "tagStatus=TAGGED")
	golden.New(t, golden.WithIgnoreFields("ImagePushedAt", "RepositoryName", "ResultMetadata")).
		Assert(t.Name(), out)
}
