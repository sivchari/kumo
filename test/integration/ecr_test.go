//go:build integration

package integration

import (
	"context"
	"encoding/base64"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ecr"
	"github.com/aws/aws-sdk-go-v2/service/ecr/types"
	"github.com/sivchari/golden"
)

func newECRClient(t *testing.T) *ecr.Client {
	t.Helper()

	return ecr.NewFromConfig(awsConfig(t), func(o *ecr.Options) {
		o.BaseEndpoint = aws.String(testEndpoint())
	})
}

func createECRRepository(t *testing.T, client *ecr.Client, name string) string {
	t.Helper()

	_, err := client.CreateRepository(t.Context(), &ecr.CreateRepositoryInput{RepositoryName: aws.String(name)})
	if err != nil {
		t.Fatal(err)
	}

	cleanupECRRepository(t, client, name)

	return name
}

func cleanupECRRepository(t *testing.T, client *ecr.Client, name string) {
	t.Helper()

	t.Cleanup(func() {
		_, _ = client.DeleteRepository(context.Background(), &ecr.DeleteRepositoryInput{
			RepositoryName: aws.String(name), Force: true,
		})
	})
}

// assertECRTime checks that a time the server gave is one of this test run.
func assertECRTime(t *testing.T, name string, got *time.Time, since time.Time) {
	t.Helper()

	// The server gives times in milliseconds, which can round one down past since.
	if got == nil || got.Before(since.Add(-time.Second)) || got.After(time.Now().Add(time.Second)) {
		t.Errorf("%s = %v, want a time after %v", name, got, since)
	}
}

// The names are fixed so that the goldens can hold the ARN and URI.
func TestECR_RepositorySettings(t *testing.T) {
	client := newECRClient(t)
	since := time.Now()
	inputs := []*ecr.CreateRepositoryInput{
		{RepositoryName: aws.String("test-ecr-settings/default")},
		{
			RepositoryName:             aws.String("test-ecr-settings/all"),
			ImageTagMutability:         types.ImageTagMutabilityImmutable,
			ImageScanningConfiguration: &types.ImageScanningConfiguration{ScanOnPush: true},
			EncryptionConfiguration: &types.EncryptionConfiguration{
				EncryptionType: types.EncryptionTypeKms,
				KmsKey:         aws.String("arn:aws:kms:us-east-1:000000000000:key/test-ecr"),
			},
		},
	}

	result := map[string]*types.Repository{}

	for _, input := range inputs {
		name := aws.ToString(input.RepositoryName)

		created, err := client.CreateRepository(t.Context(), input)
		if err != nil {
			t.Fatal(err)
		}

		cleanupECRRepository(t, client, name)

		described, err := client.DescribeRepositories(t.Context(), &ecr.DescribeRepositoriesInput{
			RepositoryNames: []string{name},
		})
		if err != nil {
			t.Fatal(err)
		}

		assertECRTime(t, name+" createdAt", described.Repositories[0].CreatedAt, since)

		result["created "+name] = created.Repository
		result["described "+name] = &described.Repositories[0]
	}

	_, err := client.CreateRepository(t.Context(), inputs[0])
	status := map[string]string{"create again": ecrErrorStatus(t, err)}

	// A repository with images is deleted only by force, with its images.
	name := inputs[1].RepositoryName
	repo := &ecrImages{t: t, client: client, repository: aws.ToString(name), names: map[string]string{}}
	repo.put("first", "v1")

	_, err = client.DeleteRepository(t.Context(), &ecr.DeleteRepositoryInput{RepositoryName: name})
	status["delete with images"] = ecrErrorStatus(t, err)
	kept := repo.list(100)

	deleted, err := client.DeleteRepository(t.Context(), &ecr.DeleteRepositoryInput{RepositoryName: name, Force: true})
	if err != nil {
		t.Fatal(err)
	}

	result["deleted "+aws.ToString(name)] = deleted.Repository

	_, err = client.DescribeRepositories(t.Context(), &ecr.DescribeRepositoriesInput{
		RepositoryNames: []string{aws.ToString(name)},
	})
	status["describe after delete"] = ecrErrorStatus(t, err)

	if _, err := client.CreateRepository(t.Context(), inputs[1]); err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("CreatedAt")).Assert(t.Name(), result)
	golden.New(t, golden.WithIgnoreOrder(false)).Assert(t.Name()+"_status", map[string]any{
		"errors":              status,
		"images kept":         kept,
		"images of a new one": repo.list(100),
	})
}

func TestECR_LifecyclePolicy(t *testing.T) {
	client := newECRClient(t)
	repository := aws.String(createECRRepository(t, client, uniqueName("test-lifecycle-policy")))
	since := time.Now()
	policy := func(count string) string {
		return `{"rules":[{"rulePriority":1,"selection":{"tagStatus":"any",` +
			`"countType":"imageCountMoreThan","countNumber":` + count + `},"action":{"type":"expire"}}]}`
	}

	get := func() (*ecr.GetLifecyclePolicyOutput, error) {
		return client.GetLifecyclePolicy(t.Context(), &ecr.GetLifecyclePolicyInput{RepositoryName: repository})
	}
	remove := func() (*ecr.DeleteLifecyclePolicyOutput, error) {
		return client.DeleteLifecyclePolicy(t.Context(), &ecr.DeleteLifecyclePolicyInput{RepositoryName: repository})
	}

	_, err := get()
	assertAPIErrorCode(t, err, "LifecyclePolicyNotFoundException")

	_, err = remove()
	assertAPIErrorCode(t, err, "LifecyclePolicyNotFoundException")

	put := func(text string) {
		t.Helper()

		out, err := client.PutLifecyclePolicy(t.Context(), &ecr.PutLifecyclePolicyInput{
			RepositoryName: repository, LifecyclePolicyText: aws.String(text),
		})
		if err != nil {
			t.Fatal(err)
		}

		if aws.ToString(out.LifecyclePolicyText) != text || aws.ToString(out.RepositoryName) != *repository {
			t.Errorf("put answered %q of %q", aws.ToString(out.LifecyclePolicyText), aws.ToString(out.RepositoryName))
		}
	}

	put(policy("10"))
	put(policy("20"))

	_, err = client.PutLifecyclePolicy(t.Context(), &ecr.PutLifecyclePolicyInput{
		RepositoryName: repository, LifecyclePolicyText: aws.String(""),
	})
	if err == nil {
		t.Error("an empty policy was taken")
	}

	got, err := get()
	if err != nil {
		t.Fatal(err)
	}

	removed, err := remove()
	if err != nil {
		t.Fatal(err)
	}

	for name, out := range map[string]struct {
		text, repository *string
		evaluated        *time.Time
	}{
		"get":    {got.LifecyclePolicyText, got.RepositoryName, got.LastEvaluatedAt},
		"delete": {removed.LifecyclePolicyText, removed.RepositoryName, removed.LastEvaluatedAt},
	} {
		if aws.ToString(out.text) != policy("20") || aws.ToString(out.repository) != *repository {
			t.Errorf("%s answered %q of %q", name, aws.ToString(out.text), aws.ToString(out.repository))
		}

		assertECRTime(t, name+" lastEvaluatedAt", out.evaluated, since)
	}

	_, err = get()
	assertAPIErrorCode(t, err, "LifecyclePolicyNotFoundException")
}

// docker login takes the token, and docker push the URI of a repository, so
// both have to name the same registry.
func TestECR_GetAuthorizationToken(t *testing.T) {
	client := newECRClient(t)
	name := createECRRepository(t, client, uniqueName("test-authorization"))

	out, err := client.GetAuthorizationToken(t.Context(), &ecr.GetAuthorizationTokenInput{})
	if err != nil {
		t.Fatal(err)
	}

	if len(out.AuthorizationData) != 1 {
		t.Fatalf("got %d authorizationData, want 1", len(out.AuthorizationData))
	}

	data := out.AuthorizationData[0]

	decoded, err := base64.StdEncoding.DecodeString(aws.ToString(data.AuthorizationToken))
	if err != nil {
		t.Fatal(err)
	}

	if user, password, ok := strings.Cut(string(decoded), ":"); !ok || user != "AWS" || password == "" {
		t.Errorf("token = %q, want AWS and a password", decoded)
	}

	if got := time.Until(aws.ToTime(data.ExpiresAt)); got < 11*time.Hour || got > 13*time.Hour {
		t.Errorf("token expires in %v, want 12 hours", got)
	}

	described, err := client.DescribeRepositories(t.Context(), &ecr.DescribeRepositoriesInput{
		RepositoryNames: []string{name},
	})
	if err != nil {
		t.Fatal(err)
	}

	host := strings.TrimPrefix(aws.ToString(data.ProxyEndpoint), "https://")
	if uri := aws.ToString(described.Repositories[0].RepositoryUri); host == "" || uri != host+"/"+name {
		t.Errorf("repositoryUri = %q, want %s under proxyEndpoint %q", uri, name, aws.ToString(data.ProxyEndpoint))
	}
}

// Terraform lists the tags of a repository whenever it reads one. kumo keeps
// none, so only the calls are checked.
func TestECR_ResourceTagCalls(t *testing.T) {
	client := newECRClient(t)
	name := createECRRepository(t, client, uniqueName("test-resource-tags"))

	out, err := client.DescribeRepositories(t.Context(), &ecr.DescribeRepositoriesInput{
		RepositoryNames: []string{name},
	})
	if err != nil {
		t.Fatal(err)
	}

	arn := out.Repositories[0].RepositoryArn

	_, err = client.TagResource(t.Context(), &ecr.TagResourceInput{
		ResourceArn: arn, Tags: []types.Tag{{Key: aws.String("env"), Value: aws.String("test")}},
	})
	if err != nil {
		t.Error(err)
	}

	if _, err := client.ListTagsForResource(t.Context(), &ecr.ListTagsForResourceInput{ResourceArn: arn}); err != nil {
		t.Error(err)
	}

	if _, err := client.UntagResource(t.Context(), &ecr.UntagResourceInput{
		ResourceArn: arn, TagKeys: []string{"env"},
	}); err != nil {
		t.Error(err)
	}
}

func TestECR_UnknownRepository(t *testing.T) {
	client := newECRClient(t)
	ctx := t.Context()
	known := createECRRepository(t, client, uniqueName("test-known-repo"))
	missing := aws.String(uniqueName("test-unknown-repo"))
	ids := []types.ImageIdentifier{{ImageTag: aws.String("v1")}}

	result := map[string]string{}
	record := func(operation string, err error) {
		t.Helper()

		result[operation] = ecrErrorStatus(t, err)
	}

	_, err := client.DescribeRepositories(ctx, &ecr.DescribeRepositoriesInput{
		RepositoryNames: []string{known, *missing},
	})
	record("DescribeRepositories", err)

	_, err = client.DeleteRepository(ctx, &ecr.DeleteRepositoryInput{RepositoryName: missing})
	record("DeleteRepository", err)

	_, err = client.PutImageTagMutability(ctx, &ecr.PutImageTagMutabilityInput{
		RepositoryName: missing, ImageTagMutability: types.ImageTagMutabilityImmutable,
	})
	record("PutImageTagMutability", err)

	_, err = client.PutImage(ctx, &ecr.PutImageInput{RepositoryName: missing, ImageManifest: aws.String("{}")})
	record("PutImage", err)

	_, err = client.ListImages(ctx, &ecr.ListImagesInput{RepositoryName: missing})
	record("ListImages", err)

	_, err = client.DescribeImages(ctx, &ecr.DescribeImagesInput{RepositoryName: missing})
	record("DescribeImages", err)

	_, err = client.BatchGetImage(ctx, &ecr.BatchGetImageInput{RepositoryName: missing, ImageIds: ids})
	record("BatchGetImage", err)

	_, err = client.BatchDeleteImage(ctx, &ecr.BatchDeleteImageInput{RepositoryName: missing, ImageIds: ids})
	record("BatchDeleteImage", err)

	_, err = client.PutLifecyclePolicy(ctx, &ecr.PutLifecyclePolicyInput{
		RepositoryName: missing, LifecyclePolicyText: aws.String("{}"),
	})
	record("PutLifecyclePolicy", err)

	_, err = client.GetLifecyclePolicy(ctx, &ecr.GetLifecyclePolicyInput{RepositoryName: missing})
	record("GetLifecyclePolicy", err)

	_, err = client.DeleteLifecyclePolicy(ctx, &ecr.DeleteLifecyclePolicyInput{RepositoryName: missing})
	record("DeleteLifecyclePolicy", err)

	golden.New(t).Assert(t.Name(), result)
}

// A caller that deletes what it lists, as a clean-up does, must still be shown
// the rest.
func TestECR_ListImagesPagingAfterDeletion(t *testing.T) {
	client := newECRClient(t)
	repository := aws.String(createECRRepository(t, client, "test-paging-images"))

	digests := make([]string, 0, 5)

	for i := range 5 {
		out, err := client.PutImage(t.Context(), &ecr.PutImageInput{
			RepositoryName: repository,
			ImageManifest:  aws.String(fmt.Sprintf(`{"schemaVersion":2,"n":%d}`, i)),
			ImageTag:       aws.String(fmt.Sprintf("v%d", i)),
		})
		if err != nil {
			t.Fatal(err)
		}

		digests = append(digests, aws.ToString(out.Image.ImageId.ImageDigest))
	}

	outcome := readOnAfterDeletion(t, func(t *testing.T, token *string) ([]string, *string) {
		t.Helper()

		out, err := client.ListImages(t.Context(), &ecr.ListImagesInput{
			RepositoryName: repository,
			MaxResults:     aws.Int32(1),
			NextToken:      token,
		})
		if err != nil {
			t.Fatal(err)
		}

		page := make([]string, 0, len(out.ImageIds))
		for _, image := range out.ImageIds {
			page = append(page, aws.ToString(image.ImageDigest))
		}

		return page, out.NextToken
	}, lastOfPage, digests, func(digest string) error {
		_, err := client.BatchDeleteImage(t.Context(), &ecr.BatchDeleteImageInput{
			RepositoryName: repository,
			ImageIds:       []types.ImageIdentifier{{ImageDigest: aws.String(digest)}},
		})

		return err
	})

	golden.New(t).Assert(t.Name(), outcome)
}

// An operation that kumo lacks must fail rather than seem to have worked.
func TestECR_UnknownAction(t *testing.T) {
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, testEndpoint(), strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}

	req.Header.Set("Content-Type", "application/x-amz-json-1.1")
	req.Header.Set("X-Amz-Target", "AmazonEC2ContainerRegistry_V20150921.NoSuchAction")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}

	if err := resp.Body.Close(); err != nil {
		t.Fatal(err)
	}

	if resp.StatusCode < http.StatusBadRequest || resp.StatusCode >= http.StatusInternalServerError {
		t.Errorf("status = %d, want a client error", resp.StatusCode)
	}
}
