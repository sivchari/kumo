//go:build integration

package integration

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ecr"
	"github.com/aws/aws-sdk-go-v2/service/ecr/types"
	"github.com/aws/aws-sdk-go-v2/service/lambda"
	lambdatypes "github.com/aws/aws-sdk-go-v2/service/lambda/types"
	"github.com/sivchari/golden"
)

const ecrAccessPolicy = `{"Version":"2012-10-17","Statement":[{"Sid":"pull","Effect":"Allow",` +
	`"Principal":{"Service":"lambda.amazonaws.com"},"Action":["ecr:BatchGetImage"]}]}`

// Terraform writes a repository policy with aws_ecr_repository_policy and reads
// it back.
func TestECR_RepositoryPolicy(t *testing.T) {
	client := newECRClient(t)
	ctx := t.Context()
	name := aws.String(createECRRepository(t, client, uniqueName("test-ecr-policy")))
	result := map[string]any{}
	get := func(step string, repository *string) {
		t.Helper()

		out, err := client.GetRepositoryPolicy(ctx, &ecr.GetRepositoryPolicyInput{RepositoryName: repository})
		if err != nil {
			result[step] = ecrErrorStatus(t, err)

			return
		}

		result[step] = aws.ToString(out.PolicyText)
	}
	set := func(step, text string) {
		t.Helper()

		_, err := client.SetRepositoryPolicy(ctx, &ecr.SetRepositoryPolicyInput{
			RepositoryName: name, PolicyText: aws.String(text),
		})
		result[step] = ecrOutcome(t, err)
	}

	get("get without a policy", name)
	set("set no policy", `{"Statement":[]}`)
	get("get after a refused set", name)
	set("set", ecrAccessPolicy)
	get("get", name)
	get("get of a missing repository", aws.String(uniqueName("test-ecr-none")))

	deleted, err := client.DeleteRepositoryPolicy(ctx, &ecr.DeleteRepositoryPolicyInput{RepositoryName: name})
	if err != nil {
		t.Fatal(err)
	}

	result["delete answers"] = aws.ToString(deleted.PolicyText)

	get("get after delete", name)

	_, err = client.DeleteRepositoryPolicy(ctx, &ecr.DeleteRepositoryPolicyInput{RepositoryName: name})
	result["delete again"] = ecrErrorStatus(t, err)

	golden.New(t).Assert(t.Name(), result)
}

func TestECR_ImageScanningConfiguration(t *testing.T) {
	client := newECRClient(t)
	ctx := t.Context()
	name := aws.String(createECRRepository(t, client, uniqueName("test-ecr-scanning")))
	result := map[string]any{}

	for _, scanOnPush := range []bool{true, false} {
		put, err := client.PutImageScanningConfiguration(ctx, &ecr.PutImageScanningConfigurationInput{
			RepositoryName:             name,
			ImageScanningConfiguration: &types.ImageScanningConfiguration{ScanOnPush: scanOnPush},
		})
		if err != nil {
			t.Fatal(err)
		}

		described, err := client.DescribeRepositories(ctx, &ecr.DescribeRepositoriesInput{
			RepositoryNames: []string{*name},
		})
		if err != nil {
			t.Fatal(err)
		}

		result[fmt.Sprintf("put %t", scanOnPush)] = []bool{
			put.ImageScanningConfiguration.ScanOnPush,
			described.Repositories[0].ImageScanningConfiguration.ScanOnPush,
		}
	}

	_, err := client.PutImageScanningConfiguration(ctx, &ecr.PutImageScanningConfigurationInput{
		RepositoryName:             aws.String(uniqueName("test-ecr-none")),
		ImageScanningConfiguration: &types.ImageScanningConfiguration{},
	})
	result["missing repository"] = ecrErrorStatus(t, err)

	golden.New(t).Assert(t.Name(), result)
}

// No test but this one reads or writes the policy of the registry.
func TestECR_Registry(t *testing.T) {
	client := newECRClient(t)
	ctx := t.Context()
	result := map[string]any{}
	get := func(step string) {
		t.Helper()

		out, err := client.GetRegistryPolicy(ctx, &ecr.GetRegistryPolicyInput{})
		if err != nil {
			result[step] = ecrErrorStatus(t, err)

			return
		}

		result[step] = aws.ToString(out.RegistryId) + " " + aws.ToString(out.PolicyText)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteRegistryPolicy(context.Background(), &ecr.DeleteRegistryPolicyInput{})
	})

	registry, err := client.DescribeRegistry(ctx, &ecr.DescribeRegistryInput{})
	if err != nil {
		t.Fatal(err)
	}

	result["registry"] = aws.ToString(registry.RegistryId)
	result["replication rules"] = len(registry.ReplicationConfiguration.Rules)

	get("get without a policy")

	_, err = client.PutRegistryPolicy(ctx, &ecr.PutRegistryPolicyInput{PolicyText: aws.String("{}")})
	result["put no policy"] = ecrOutcome(t, err)

	_, err = client.PutRegistryPolicy(ctx, &ecr.PutRegistryPolicyInput{PolicyText: aws.String(ecrAccessPolicy)})
	result["put"] = ecrOutcome(t, err)

	get("get")

	_, err = client.DeleteRegistryPolicy(ctx, &ecr.DeleteRegistryPolicyInput{})
	result["delete"] = ecrOutcome(t, err)

	get("get after delete")

	golden.New(t).Assert(t.Name(), result)
}

func TestECR_LifecyclePolicyPreview(t *testing.T) {
	images := newECRImages(t, types.ImageTagMutabilityMutable)
	client, ctx, name := images.client, t.Context(), aws.String(images.repository)
	result := map[string]any{}

	_, err := client.GetLifecyclePolicyPreview(ctx, &ecr.GetLifecyclePolicyPreviewInput{RepositoryName: name})
	result["get before start"] = ecrErrorStatus(t, err)

	_, err = client.StartLifecyclePolicyPreview(ctx, &ecr.StartLifecyclePolicyPreviewInput{RepositoryName: name})
	result["start without any policy"] = ecrErrorStatus(t, err)

	for _, image := range [][2]string{{"oldest", "dev-1"}, {"older", ""}, {"newer", "dev-2"}, {"newest", "prod-1"}} {
		result["push "+image[0]] = images.put(image[0], image[1])
	}

	// The newest dev image stays, the older one moves to the archive and what
	// has no tag expires.
	policy := `{"rules":[{"rulePriority":1,"selection":{"tagStatus":"tagged","tagPrefixList":["dev"],` +
		`"countType":"imageCountMoreThan","countNumber":1},` +
		`"action":{"type":"transition","targetStorageClass":"archive"}},` +
		`{"rulePriority":2,"selection":{"tagStatus":"any","countType":"imageCountMoreThan","countNumber":1},` +
		`"action":{"type":"expire"}}]}`

	started, err := client.StartLifecyclePolicyPreview(ctx, &ecr.StartLifecyclePolicyPreviewInput{
		RepositoryName: name, LifecyclePolicyText: aws.String(policy),
	})
	if err != nil {
		t.Fatal(err)
	}

	result["start"] = []any{started.Status, aws.ToString(started.LifecyclePolicyText) == policy}

	page := func(step string, input *ecr.GetLifecyclePolicyPreviewInput) *string {
		t.Helper()

		input.RepositoryName = name

		out, err := client.GetLifecyclePolicyPreview(ctx, input)
		if err != nil {
			result[step] = ecrErrorStatus(t, err)

			return nil
		}

		entries := []string{}
		for _, entry := range out.PreviewResults {
			entries = append(entries, fmt.Sprintf("%s:%s %d %s %s %s", images.names[aws.ToString(entry.ImageDigest)],
				strings.Join(entry.ImageTags, ","), aws.ToInt32(entry.AppliedRulePriority), entry.Action.Type,
				entry.Action.TargetStorageClass, entry.StorageClass))
		}

		archiving := []string{}
		for _, count := range out.Summary.TransitioningImageTotalCounts {
			archiving = append(archiving, fmt.Sprintf("%s %d", count.TargetStorageClass, aws.ToInt32(count.ImageTotalCount)))
		}

		result[step] = map[string]any{
			"status":  out.Status,
			"results": strings.Join(entries, "; "),
			"summary": fmt.Sprintf("expiring %d, transitioning %v",
				aws.ToInt32(out.Summary.ExpiringImageTotalCount), archiving),
			"more": out.NextToken != nil,
		}

		return out.NextToken
	}

	page("all", &ecr.GetLifecyclePolicyPreviewInput{})

	next := page("first page", &ecr.GetLifecyclePolicyPreviewInput{MaxResults: aws.Int32(1)})
	page("second page", &ecr.GetLifecyclePolicyPreviewInput{MaxResults: aws.Int32(1), NextToken: next})
	page("untagged", &ecr.GetLifecyclePolicyPreviewInput{
		Filter: &types.LifecyclePolicyPreviewFilter{TagStatus: types.TagStatusUntagged},
	})
	page("by tag", &ecr.GetLifecyclePolicyPreviewInput{
		ImageIds: []types.ImageIdentifier{{ImageTag: aws.String("dev-1")}},
	})
	page("by tag with a page size", &ecr.GetLifecyclePolicyPreviewInput{
		ImageIds: []types.ImageIdentifier{{ImageTag: aws.String("dev-1")}}, MaxResults: aws.Int32(1),
	})
	page("page of 0", &ecr.GetLifecyclePolicyPreviewInput{MaxResults: aws.Int32(0)})

	// A preview changes nothing.
	result["images after"] = len(images.list(maxECRPages))

	_, err = client.PutLifecyclePolicy(ctx, &ecr.PutLifecyclePolicyInput{
		RepositoryName: name, LifecyclePolicyText: aws.String(policy),
	})
	if err != nil {
		t.Fatal(err)
	}

	stored, err := client.StartLifecyclePolicyPreview(ctx, &ecr.StartLifecyclePolicyPreviewInput{RepositoryName: name})
	result["start with the stored policy"] = ecrOutcome(t, err)

	if err == nil {
		result["stored policy previewed"] = aws.ToString(stored.LifecyclePolicyText) == policy
	}

	golden.New(t).Assert(t.Name(), result)
}

// Lambda reports the digest of the image that the tag was on when the code was
// set, as the repository holds it.
func TestLambda_ImageFromECR(t *testing.T) {
	images := newECRImages(t, types.ImageTagMutabilityMutable)
	client := newLambdaClient(t)
	ctx := t.Context()
	name := aws.String(uniqueName("test-image-from-ecr"))

	described, err := images.client.DescribeRepositories(ctx, &ecr.DescribeRepositoriesInput{
		RepositoryNames: []string{images.repository},
	})
	if err != nil {
		t.Fatal(err)
	}

	repository := aws.ToString(described.Repositories[0].RepositoryUri)
	resolved := func(step, image string) {
		t.Helper()

		got, err := client.GetFunction(ctx, &lambda.GetFunctionInput{FunctionName: name})
		if err != nil {
			t.Fatal(err)
		}

		want := repository + "@" + images.digest(image)
		if uri := aws.ToString(got.Code.ResolvedImageUri); uri != want {
			t.Errorf("%s: ResolvedImageUri = %q, want %q", step, uri, want)
		}

		if sum := "sha256:" + aws.ToString(got.Configuration.CodeSha256); sum != images.digest(image) {
			t.Errorf("%s: CodeSha256 = %q, want that of %q", step, sum, images.digest(image))
		}
	}

	images.put("first", "v1")
	images.put("default", "latest")

	_, err = client.CreateFunction(ctx, &lambda.CreateFunctionInput{
		FunctionName: name,
		Role:         aws.String(lambdaRoleARN),
		PackageType:  lambdatypes.PackageTypeImage,
		Code:         &lambdatypes.FunctionCode{ImageUri: aws.String(repository + ":v1")},
	})
	if err != nil {
		t.Fatal(err)
	}

	deleteLambdaFunctionAfter(t, client, *name)
	resolved("create", "first")

	// The function keeps the image when the tag moves, until its code is
	// updated.
	images.put("second", "v1")
	resolved("tag moved", "first")

	for _, update := range [][3]string{
		{"update", repository + ":v1", "second"},
		{"update without a tag", repository, "default"},
	} {
		_, err := client.UpdateFunctionCode(ctx, &lambda.UpdateFunctionCodeInput{
			FunctionName: name, ImageUri: aws.String(update[1]),
		})
		if err != nil {
			t.Fatal(err)
		}

		resolved(update[0], update[2])
	}

	// A tag that was never pushed leaves the function as it would be without
	// the repository: Terraform setups name images that no one pushed to kumo.
	unpushed, err := client.UpdateFunctionCode(ctx, &lambda.UpdateFunctionCodeInput{
		FunctionName: name, ImageUri: aws.String(repository + ":unpushed"),
	})
	if err != nil {
		t.Fatal(err)
	}

	if sum := "sha256:" + aws.ToString(unpushed.CodeSha256); sum == images.digest("default") {
		t.Errorf("CodeSha256 of an unpushed tag = that of the image before")
	}
}
