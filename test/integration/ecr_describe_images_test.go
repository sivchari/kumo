//go:build integration

package integration

import (
	"crypto/sha256"
	"fmt"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ecr"
	"github.com/aws/aws-sdk-go-v2/service/ecr/types"
	"github.com/sivchari/golden"
)

const (
	// describedImageManifest declares 1000 bytes of config and 2000 and 3000
	// bytes of layers.
	describedImageManifest = `{"schemaVersion":2,` +
		`"mediaType":"application/vnd.docker.distribution.manifest.v2+json",` +
		`"config":{"mediaType":"application/vnd.docker.container.image.v1+json","size":1000,` +
		`"digest":"sha256:1111111111111111111111111111111111111111111111111111111111111111"},` +
		`"layers":[{"mediaType":"application/vnd.docker.image.rootfs.diff.tar.gzip","size":2000,` +
		`"digest":"sha256:2222222222222222222222222222222222222222222222222222222222222222"},` +
		`{"mediaType":"application/vnd.docker.image.rootfs.diff.tar.gzip","size":3000,` +
		`"digest":"sha256:3333333333333333333333333333333333333333333333333333333333333333"}]}`
)

// describedImages is a repository with an image under two tags, an index of it
// and an untagged referrer of it.
type describedImages struct {
	repository             string
	image, index, referrer string
}

func newDescribedImages(t *testing.T, client *ecr.Client) describedImages {
	t.Helper()

	repo := describedImages{repository: createECRRepository(t, client, uniqueName("test-describe-images"))}
	put := func(manifest, tag string) {
		t.Helper()

		input := &ecr.PutImageInput{RepositoryName: aws.String(repo.repository), ImageManifest: aws.String(manifest)}
		if tag != "" {
			input.ImageTag = aws.String(tag)
		}

		if _, err := client.PutImage(t.Context(), input); err != nil {
			t.Fatal(err)
		}
	}

	repo.image = manifestDigest(describedImageManifest)
	put(describedImageManifest, "v1")
	put(describedImageManifest, "stable")

	index := fmt.Sprintf(`{"schemaVersion":2,"mediaType":"application/vnd.oci.image.index.v1+json",`+
		`"manifests":[{"mediaType":"application/vnd.docker.distribution.manifest.v2+json","size":%d,"digest":%q}]}`,
		len(describedImageManifest), repo.image)
	repo.index = manifestDigest(index)
	put(index, "multi")

	referrer := fmt.Sprintf(`{"schemaVersion":2,"artifactType":"application/vnd.example.signature",`+
		`"config":{"mediaType":"application/vnd.oci.empty.v1+json","size":2,"digest":"sha256:44"},`+
		`"layers":[{"mediaType":"application/octet-stream","size":40,"digest":"sha256:55"}],`+
		`"subject":{"mediaType":"application/vnd.docker.distribution.manifest.v2+json","size":%d,"digest":%q}}`,
		len(describedImageManifest), repo.image)
	repo.referrer = manifestDigest(referrer)
	put(referrer, "")

	return repo
}

func manifestDigest(manifest string) string {
	return fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(manifest)))
}

func describeImagesGolden(t *testing.T) *golden.Golden {
	t.Helper()

	return golden.New(t, golden.WithIgnoreFields(
		"ImagePushedAt", "RegistryId", "RepositoryName", "NextToken", "ResultMetadata",
	))
}

func TestECR_DescribeImages(t *testing.T) {
	client := newECRClient(t)
	repo := newDescribedImages(t, client)

	for name, input := range map[string]*ecr.DescribeImagesInput{
		"all":      {},
		"byTag":    {ImageIds: []types.ImageIdentifier{{ImageTag: aws.String("v1")}}},
		"byDigest": {ImageIds: []types.ImageIdentifier{{ImageDigest: aws.String(repo.index)}}},
		"sameImageTwice": {ImageIds: []types.ImageIdentifier{
			{ImageTag: aws.String("v1")},
			{ImageTag: aws.String("stable"), ImageDigest: aws.String(repo.image)},
		}},
		"tagged":    {Filter: &types.DescribeImagesFilter{TagStatus: types.TagStatusTagged}},
		"untagged":  {Filter: &types.DescribeImagesFilter{TagStatus: types.TagStatusUntagged}},
		"archived":  {Filter: &types.DescribeImagesFilter{ImageStatus: types.ImageStatusFilterArchived}},
		"anyStatus": {Filter: &types.DescribeImagesFilter{ImageStatus: types.ImageStatusFilterAny}},
	} {
		input.RepositoryName = aws.String(repo.repository)

		out, err := client.DescribeImages(t.Context(), input)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}

		describeImagesGolden(t).Assert(t.Name()+"_"+name, out)

		for _, detail := range out.ImageDetails {
			if detail.ImagePushedAt == nil || detail.ImagePushedAt.IsZero() {
				t.Errorf("%s: %s has no imagePushedAt", name, aws.ToString(detail.ImageDigest))
			}
		}
	}
}

// All images are ACTIVE, as kumo archives none.
func TestECR_ListImagesByImageStatus(t *testing.T) {
	client := newECRClient(t)
	repo := newDescribedImages(t, client)

	list := func(status types.ImageStatusFilter) (*ecr.ListImagesOutput, error) {
		return client.ListImages(t.Context(), &ecr.ListImagesInput{
			RepositoryName: aws.String(repo.repository),
			Filter:         &types.ListImagesFilter{ImageStatus: status},
		})
	}

	listed := map[string]int{}

	for _, status := range []types.ImageStatusFilter{
		types.ImageStatusFilterActive, types.ImageStatusFilterAny,
		types.ImageStatusFilterArchived, types.ImageStatusFilterActivating,
	} {
		out, err := list(status)
		if err != nil {
			t.Fatal(err)
		}

		listed[string(status)] = len(out.ImageIds)
	}

	golden.New(t).Assert(t.Name(), listed)

	_, err := list("GONE")
	assertAPIErrorCode(t, err, "InvalidParameterException")
}

// A manifest without a media type takes the one of the PutImage request.
func TestECR_DescribeImagesGivenMediaType(t *testing.T) {
	client := newECRClient(t)
	repository := createECRRepository(t, client, uniqueName("test-given-media-type"))

	_, err := client.PutImage(t.Context(), &ecr.PutImageInput{
		RepositoryName:         aws.String(repository),
		ImageManifest:          aws.String(`{"schemaVersion":2}`),
		ImageManifestMediaType: aws.String("application/vnd.oci.image.manifest.v1+json"),
	})
	if err != nil {
		t.Fatal(err)
	}

	out, err := client.DescribeImages(t.Context(), &ecr.DescribeImagesInput{RepositoryName: aws.String(repository)})
	if err != nil {
		t.Fatal(err)
	}

	describeImagesGolden(t).Assert(t.Name(), out)
}

func TestECR_DescribeImagesPaging(t *testing.T) {
	client := newECRClient(t)
	repo := newDescribedImages(t, client)

	var pages [][]string

	paginator := ecr.NewDescribeImagesPaginator(client, &ecr.DescribeImagesInput{
		RepositoryName: aws.String(repo.repository), MaxResults: aws.Int32(1),
	})

	for paginator.HasMorePages() && len(pages) < maxECRPages {
		page, err := paginator.NextPage(t.Context())
		if err != nil {
			t.Fatal(err)
		}

		digests := []string{}
		for _, detail := range page.ImageDetails {
			digests = append(digests, aws.ToString(detail.ImageDigest))
		}

		pages = append(pages, digests)
	}

	// Newest first.
	golden.New(t, golden.WithIgnoreOrder(false)).Assert(t.Name(), pages)
}

func TestECR_DescribeImagesErrors(t *testing.T) {
	client := newECRClient(t)
	repo := newDescribedImages(t, client)

	first, err := client.DescribeImages(t.Context(), &ecr.DescribeImagesInput{
		RepositoryName: aws.String(repo.repository), MaxResults: aws.Int32(1),
	})
	if err != nil {
		t.Fatal(err)
	}

	byTag := func(tag, digest string) []types.ImageIdentifier {
		id := types.ImageIdentifier{ImageTag: aws.String(tag)}
		if digest != "" {
			id.ImageDigest = aws.String(digest)
		}

		return []types.ImageIdentifier{id}
	}

	for name, test := range map[string]struct {
		input ecr.DescribeImagesInput
		code  string
	}{
		"unknownTag":    {ecr.DescribeImagesInput{ImageIds: byTag("missing", "")}, "ImageNotFoundException"},
		"tagOfAnother":  {ecr.DescribeImagesInput{ImageIds: byTag("v1", repo.index)}, "ImageNotFoundException"},
		"emptyImageID":  {ecr.DescribeImagesInput{ImageIds: []types.ImageIdentifier{{}}}, "InvalidParameterException"},
		"noImageIDs":    {ecr.DescribeImagesInput{ImageIds: []types.ImageIdentifier{}}, "InvalidParameterException"},
		"idsAndResults": {ecr.DescribeImagesInput{ImageIds: byTag("v1", ""), MaxResults: aws.Int32(1)}, "InvalidParameterException"},
		"idsAndToken":   {ecr.DescribeImagesInput{ImageIds: byTag("v1", ""), NextToken: first.NextToken}, "InvalidParameterException"},
		"zeroResults":   {ecr.DescribeImagesInput{MaxResults: aws.Int32(0)}, "InvalidParameterException"},
		"manyResults":   {ecr.DescribeImagesInput{MaxResults: aws.Int32(1001)}, "InvalidParameterException"},
		"badToken":      {ecr.DescribeImagesInput{NextToken: aws.String("not-a-token")}, "InvalidParameterException"},
		"tokenOfAnotherFilter": {ecr.DescribeImagesInput{
			NextToken: first.NextToken,
			Filter:    &types.DescribeImagesFilter{TagStatus: types.TagStatusTagged},
		}, "InvalidParameterException"},
		"badTagStatus": {
			ecr.DescribeImagesInput{Filter: &types.DescribeImagesFilter{TagStatus: "SOMETIMES"}},
			"InvalidParameterException",
		},
		"badImageStatus": {
			ecr.DescribeImagesInput{Filter: &types.DescribeImagesFilter{ImageStatus: "GONE"}},
			"InvalidParameterException",
		},
	} {
		t.Run(name, func(t *testing.T) {
			input := test.input
			input.RepositoryName = aws.String(repo.repository)

			_, err := client.DescribeImages(t.Context(), &input)
			assertAPIErrorCode(t, err, test.code)
		})
	}

	_, err = client.DescribeImages(t.Context(), &ecr.DescribeImagesInput{
		RepositoryName: aws.String(uniqueName("test-unknown-repo")),
	})
	assertAPIErrorCode(t, err, "RepositoryNotFoundException")
}
