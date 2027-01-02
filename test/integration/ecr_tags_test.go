//go:build integration

package integration

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	awshttp "github.com/aws/aws-sdk-go-v2/aws/transport/http"
	"github.com/aws/aws-sdk-go-v2/service/ecr"
	"github.com/aws/aws-sdk-go-v2/service/ecr/types"
	"github.com/aws/smithy-go"
	"github.com/sivchari/golden"
)

// ecrImages is a repository whose images are named after their manifests, so
// that results read as "name:tag".
type ecrImages struct {
	t          *testing.T
	client     *ecr.Client
	repository string
	names      map[string]string
}

func newECRImages(t *testing.T, mutability types.ImageTagMutability) *ecrImages {
	t.Helper()

	client := newECRClient(t)
	repository := uniqueName("test-image-tags")

	_, err := client.CreateRepository(t.Context(), &ecr.CreateRepositoryInput{
		RepositoryName: aws.String(repository), ImageTagMutability: mutability,
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteRepository(context.Background(), &ecr.DeleteRepositoryInput{
			RepositoryName: aws.String(repository), Force: true,
		})
	})

	return &ecrImages{t: t, client: client, repository: repository, names: map[string]string{}}
}

func (r *ecrImages) manifest(name string) string {
	manifest := fmt.Sprintf(`{"schemaVersion":2,"name":%q}`, name)
	r.names[r.digest(name)] = name

	return manifest
}

func (r *ecrImages) digest(name string) string {
	return fmt.Sprintf("sha256:%x", sha256.Sum256(fmt.Appendf(nil, `{"schemaVersion":2,"name":%q}`, name)))
}

// put pushes the named manifest and returns "ok" or the error code. An empty
// tag pushes without one.
func (r *ecrImages) put(name, tag string) string {
	input := &ecr.PutImageInput{RepositoryName: aws.String(r.repository), ImageManifest: aws.String(r.manifest(name))}
	if tag != "" {
		input.ImageTag = aws.String(tag)
	}

	_, err := r.client.PutImage(r.t.Context(), input)

	var apiErr smithy.APIError

	switch {
	case err == nil:
		return "ok"
	case errors.As(err, &apiErr):
		return apiErr.ErrorCode()
	default:
		r.t.Fatal(err)

		return ""
	}
}

func (r *ecrImages) render(id types.ImageIdentifier) string {
	return r.names[aws.ToString(id.ImageDigest)] + ":" + aws.ToString(id.ImageTag)
}

// list returns every entry of ListImages, read in pages of pageSize.
func (r *ecrImages) list(pageSize int32) []string {
	entries := []string{}
	paginator := ecr.NewListImagesPaginator(r.client, &ecr.ListImagesInput{
		RepositoryName: aws.String(r.repository), MaxResults: aws.Int32(pageSize),
	})

	for pages := 0; paginator.HasMorePages() && pages < maxECRPages; pages++ {
		page, err := paginator.NextPage(r.t.Context())
		if err != nil {
			r.t.Fatal(err)
		}

		for _, id := range page.ImageIds {
			entries = append(entries, r.render(id))
		}
	}

	return entries
}

func (r *ecrImages) failures(failures []types.ImageFailure) []string {
	out := []string{}
	for _, failure := range failures {
		out = append(out, r.render(*failure.ImageId)+" "+string(failure.FailureCode))
	}

	return out
}

func (r *ecrImages) get(id types.ImageIdentifier) []string {
	out, err := r.client.BatchGetImage(r.t.Context(), &ecr.BatchGetImageInput{
		RepositoryName: aws.String(r.repository), ImageIds: []types.ImageIdentifier{id},
	})
	if err != nil {
		r.t.Fatal(err)
	}

	got := r.failures(out.Failures)
	for _, image := range out.Images {
		got = append(got, r.render(*image.ImageId))
	}

	return got
}

// remove deletes id and returns what was deleted and what failed.
func (r *ecrImages) remove(id types.ImageIdentifier) []string {
	out, err := r.client.BatchDeleteImage(r.t.Context(), &ecr.BatchDeleteImageInput{
		RepositoryName: aws.String(r.repository), ImageIds: []types.ImageIdentifier{id},
	})
	if err != nil {
		r.t.Fatal(err)
	}

	got := r.failures(out.Failures)
	for _, deleted := range out.ImageIds {
		got = append(got, r.render(deleted))
	}

	return got
}

func TestECR_ImageTags(t *testing.T) {
	repo := newECRImages(t, types.ImageTagMutabilityMutable)
	result := map[string][]string{}

	result["1 put"] = []string{repo.put("first", "v1"), repo.put("first", "stable"), repo.put("second", "v2")}
	result["2 put again"] = []string{repo.put("first", "v1"), repo.put("first", "")}
	result["3 list"] = repo.list(100)
	result["4 list one by one"] = repo.list(1)

	result["5 move stable"] = []string{repo.put("second", "stable")}
	result["6 list"] = repo.list(100)

	result["7 get by tag"] = repo.get(types.ImageIdentifier{ImageTag: aws.String("stable")})
	result["8 get by digest"] = repo.get(types.ImageIdentifier{ImageDigest: aws.String(repo.digest("second"))})
	result["9 get by digest and the tag of another image"] = repo.get(types.ImageIdentifier{
		ImageDigest: aws.String(repo.digest("first")), ImageTag: aws.String("stable"),
	})

	result["10 delete one of two tags"] = repo.remove(types.ImageIdentifier{ImageTag: aws.String("stable")})
	result["11 list"] = repo.list(100)
	result["12 delete the last tag"] = repo.remove(types.ImageIdentifier{ImageTag: aws.String("v1")})
	result["13 list"] = repo.list(100)
	result["14 delete by digest"] = append(
		[]string{repo.put("second", "latest")},
		repo.remove(types.ImageIdentifier{ImageDigest: aws.String(repo.digest("second"))})...,
	)
	result["15 list"] = repo.list(100)
	result["16 delete an unknown tag"] = repo.remove(types.ImageIdentifier{ImageTag: aws.String("v1")})

	golden.New(t, golden.WithIgnoreOrder(false)).Assert(t.Name(), result)
}

// A push that an immutable repository already has must answer that the image
// exists, not that the tag is taken.
func TestECR_ImmutableImageTags(t *testing.T) {
	repo := newECRImages(t, types.ImageTagMutabilityImmutable)

	golden.New(t, golden.WithIgnoreOrder(false)).Assert(t.Name(), map[string][]string{
		"put": {
			repo.put("first", "v1"),
			repo.put("second", "v1"),
			repo.put("first", "v1"),
			repo.put("first", "v2"),
		},
		"list": repo.list(100),
	})
}

// PutImage and BatchGetImage give a manifest back as it was pushed, with the
// media type that it names, or else the one given with it.
func TestECR_ImageReadBack(t *testing.T) {
	client := newECRClient(t)
	// The name is fixed, as the golden holds it.
	repository := aws.String(createECRRepository(t, client, "test-ecr-read-back"))

	const (
		given   = "application/vnd.oci.image.manifest.v1+json"
		unnamed = `{"schemaVersion":2}`
	)

	put := func(manifest, tag, mediaType string) *types.Image {
		t.Helper()

		input := &ecr.PutImageInput{
			RepositoryName: repository, ImageManifest: aws.String(manifest), ImageTag: aws.String(tag),
		}
		if mediaType != "" {
			input.ImageManifestMediaType = aws.String(mediaType)
		}

		out, err := client.PutImage(t.Context(), input)
		if err != nil {
			t.Fatal(err)
		}

		return out.Image
	}

	images := map[string]any{
		"put with its own type": put(describedImageManifest, "v1", given),
		"put with a given type": put(unnamed, "given", given),
		"put again without one": put(unnamed, "again", ""),
	}

	own, other := aws.String(manifestDigest(describedImageManifest)), aws.String(manifestDigest(unnamed))

	got, err := client.BatchGetImage(t.Context(), &ecr.BatchGetImageInput{
		RepositoryName: repository,
		ImageIds: []types.ImageIdentifier{
			{ImageTag: aws.String("v1")},
			{ImageDigest: other},
			{ImageTag: aws.String("missing")},
			{ImageTag: aws.String("missing"), ImageDigest: own},
			{ImageTag: aws.String("given"), ImageDigest: own},
			{ImageDigest: aws.String("sha256:xyz")},
			{},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	failures := []string{}
	for _, failure := range got.Failures {
		failures = append(failures, fmt.Sprintf("%s %s %s", aws.ToString(failure.ImageId.ImageTag),
			aws.ToString(failure.ImageId.ImageDigest), failure.FailureCode))
	}

	images["got"] = got.Images
	images["failures"] = failures

	golden.New(t).Assert(t.Name(), images)
}

// ecrErrorStatus returns the code and HTTP status of err.
func ecrErrorStatus(t *testing.T, err error) string {
	t.Helper()

	var apiErr smithy.APIError

	var respErr *awshttp.ResponseError

	if !errors.As(err, &apiErr) || !errors.As(err, &respErr) {
		t.Fatalf("expected an API error response, got %v", err)
	}

	return fmt.Sprintf("%s %d", apiErr.ErrorCode(), respErr.HTTPStatusCode())
}
