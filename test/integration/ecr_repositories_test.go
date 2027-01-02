//go:build integration

package integration

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ecr"
	"github.com/aws/aws-sdk-go-v2/service/ecr/types"
	"github.com/aws/smithy-go"
	"github.com/sivchari/golden"
)

// ecrOutcome returns "ok", or the code, status and message of the refusal.
func ecrOutcome(t *testing.T, err error) string {
	t.Helper()

	if err == nil {
		return "ok"
	}

	status := ecrErrorStatus(t, err)

	var apiErr smithy.APIError

	errors.As(err, &apiErr)

	return status + ": " + apiErr.ErrorMessage()
}

func ecrTags(pairs ...string) []types.Tag {
	tags := []types.Tag{}
	for i := 0; i < len(pairs); i += 2 {
		tags = append(tags, types.Tag{Key: aws.String(pairs[i]), Value: aws.String(pairs[i+1])})
	}

	return tags
}

// Terraform reads the tags of a repository back after every apply, so they have
// to be the ones it wrote.
func TestECR_RepositoryTags(t *testing.T) {
	client := newECRClient(t)
	ctx := t.Context()
	name := "test-ecr-tags"

	created, err := client.CreateRepository(ctx, &ecr.CreateRepositoryInput{
		RepositoryName: aws.String(name), Tags: ecrTags("env", "dev", "owner", "a"),
	})
	if err != nil {
		t.Fatal(err)
	}

	cleanupECRRepository(t, client, name)

	arn := aws.ToString(created.Repository.RepositoryArn)
	result := map[string]any{}
	list := func(step string) {
		t.Helper()

		out, err := client.ListTagsForResource(ctx, &ecr.ListTagsForResourceInput{ResourceArn: aws.String(arn)})
		if err != nil {
			t.Fatal(err)
		}

		tags := map[string]string{}
		for _, tag := range out.Tags {
			tags[aws.ToString(tag.Key)] = aws.ToString(tag.Value)
		}

		result[step] = tags
	}
	tag := func(arn string, tags []types.Tag) string {
		t.Helper()

		_, err := client.TagResource(ctx, &ecr.TagResourceInput{ResourceArn: aws.String(arn), Tags: tags})

		return ecrOutcome(t, err)
	}
	untag := func(keys ...string) string {
		t.Helper()

		_, err := client.UntagResource(ctx, &ecr.UntagResourceInput{ResourceArn: aws.String(arn), TagKeys: keys})

		return ecrOutcome(t, err)
	}

	list("1 created")

	result["2 tag"] = tag(arn, ecrTags("env", "prod", "team", ""))
	list("2 tagged")

	result["3 untag"] = untag("owner", "absent")
	list("3 untagged")

	many := []string{}
	for i := range 49 {
		many = append(many, fmt.Sprintf("key-%02d", i), "v")
	}

	result["refused"] = map[string]string{
		"no key":                    tag(arn, ecrTags("", "v")),
		"key of 129":                tag(arn, ecrTags(strings.Repeat("k", 129), "v")),
		"value of 257":              tag(arn, ecrTags("k", strings.Repeat("v", 257))),
		"reserved prefix":           tag(arn, ecrTags("aws:owner", "v")),
		"more than 50":              tag(arn, ecrTags(many...)),
		"unknown repository":        tag(arn+"-absent", ecrTags("k", "v")),
		"repository elsewhere":      tag(strings.Replace(arn, "000000000000", "999999999999", 1), ecrTags("k", "v")),
		"not a repository ARN":      tag("arn:aws:sqs:us-east-1:000000000000:queue", ecrTags("k", "v")),
		"untag the reserved prefix": untag("aws:owner"),
	}
	list("4 after the refusals")

	result["at the limits"] = tag(arn, ecrTags(strings.Repeat("k", 128), strings.Repeat("v", 256)))

	refused := "test-ecr-tags-refused"
	_, err = client.CreateRepository(ctx, &ecr.CreateRepositoryInput{
		RepositoryName: aws.String(refused), Tags: ecrTags("aws:owner", "v"),
	})
	result["create with a bad tag"] = ecrOutcome(t, err)
	cleanupECRRepository(t, client, refused)

	_, err = client.DescribeRepositories(ctx, &ecr.DescribeRepositoriesInput{RepositoryNames: []string{refused}})
	result["describe after the refused create"] = ecrOutcome(t, err)

	golden.New(t).Assert(t.Name(), result)
}

func TestECR_RepositoryValidation(t *testing.T) {
	client := newECRClient(t)
	ctx := t.Context()
	create := func(input *ecr.CreateRepositoryInput) string {
		t.Helper()

		_, err := client.CreateRepository(ctx, input)
		if err == nil {
			cleanupECRRepository(t, client, aws.ToString(input.RepositoryName))
		}

		return ecrOutcome(t, err)
	}
	describe := func(names []string) string {
		t.Helper()

		_, err := client.DescribeRepositories(ctx, &ecr.DescribeRepositoriesInput{RepositoryNames: names})

		return ecrOutcome(t, err)
	}
	encrypted := func(encryption types.EncryptionType) string {
		t.Helper()

		return create(&ecr.CreateRepositoryInput{
			RepositoryName:          aws.String("test-ecr-encryption-" + strings.ToLower(strings.ReplaceAll(string(encryption), "_", "-"))),
			EncryptionConfiguration: &types.EncryptionConfiguration{EncryptionType: encryption},
		})
	}

	result := map[string]string{}
	for label, name := range map[string]string{
		"one character":         "q",
		"upper case":            "Test-ecr-name",
		"space":                 "test ecr name",
		"leading slash":         "/test-ecr-name",
		"trailing separator":    "test-ecr-name-",
		"two periods":           "test..ecr",
		"empty segment":         "test//ecr",
		"two underscores":       "test__ecr",
		"hyphens":               "test--ecr",
		"segments":              "test-ecr/name.v1_x",
		"two characters":        "q7",
		"256 characters":        strings.Repeat("q", 256),
		"257 characters":        strings.Repeat("q", 257),
		"tag in the place of a": "test-ecr:latest",
	} {
		result["name: "+label] = strings.ReplaceAll(create(&ecr.CreateRepositoryInput{
			RepositoryName: aws.String(name),
		}), strings.Repeat("q", 256), "q...")
	}

	result["encryption: AES256"] = encrypted(types.EncryptionTypeAes256)
	result["encryption: KMS"] = encrypted(types.EncryptionTypeKms)
	result["encryption: KMS_DSSE"] = encrypted(types.EncryptionTypeKmsDsse)
	result["encryption: unknown"] = encrypted("NONE")

	names := make([]string, 101)
	for i := range names {
		names[i] = "test-ecr/name.v1_x"
	}

	result["describe 101 names"] = describe(names)
	result["describe an empty list"] = describe([]string{})

	golden.New(t).Assert(t.Name(), result)
}

func TestECR_PutImageValidation(t *testing.T) {
	client := newECRClient(t)
	ctx := t.Context()
	repo := newECRImages(t, types.ImageTagMutabilityMutable)
	put := func(manifest, tag string) string {
		t.Helper()

		input := &ecr.PutImageInput{
			RepositoryName: aws.String(repo.repository), ImageManifest: aws.String(manifest),
		}
		if tag != "" {
			input.ImageTag = aws.String(tag)
		}

		_, err := client.PutImage(ctx, input)
		outcome := ecrOutcome(t, err)

		return strings.ReplaceAll(outcome, repo.repository, "REPOSITORY")
	}
	// sized returns a manifest of that many bytes.
	sized := func(size int) string {
		const frame = `{"annotations":""}`

		return `{"annotations":"` + strings.Repeat("a", size-len(frame)) + `"}`
	}

	repo.put("present", "v1")

	present := repo.digest("present")
	absent := repo.digest("absent")
	index := func(digests ...string) string {
		children := []string{}
		for _, digest := range digests {
			children = append(children, fmt.Sprintf(`{"digest":%q}`, digest))
		}

		return `{"schemaVersion":2,"manifests":[` + strings.Join(children, ",") + `]}`
	}

	result := map[string]any{
		"empty manifest":          put("", "a"),
		"not JSON":                put("manifest", "b"),
		"a JSON array":            put("[{}]", "c"),
		"null":                    put("null", "d"),
		"layers of a wrong type":  put(`{"layers":{}}`, "e"),
		"4194304 bytes":           put(sized(4194304), "largest"),
		"4194305 bytes":           put(sized(4194305), "f"),
		"tag with a space":        put(`{"n":1}`, "bad tag"),
		"tag with a slash":        put(`{"n":2}`, "a/b"),
		"tag of 301 characters":   put(`{"n":3}`, strings.Repeat("a", 301)),
		"tag of 300 characters":   put(`{"n":4}`, strings.Repeat("a", 300)),
		"tag of every character":  put(`{"n":5}`, "_V1.0-rc"),
		"index of a missing one":  put(index(absent), "g"),
		"index of one of two":     put(index(present, absent), "h"),
		"index of the held image": put(index(present), "multi"),
	}

	images, err := client.ListImages(ctx, &ecr.ListImagesInput{RepositoryName: aws.String(repo.repository)})
	if err != nil {
		t.Fatal(err)
	}

	result["images"] = len(images.ImageIds)

	golden.New(t).Assert(t.Name(), result)
}

// Deleting an image that an index names would leave a multi-platform tag that
// cannot be pulled.
func TestECR_DeleteImageOfIndex(t *testing.T) {
	client := newECRClient(t)
	repo := newECRImages(t, types.ImageTagMutabilityMutable)
	put := func(name, manifest, tag string) types.ImageIdentifier {
		t.Helper()

		out, err := client.PutImage(t.Context(), &ecr.PutImageInput{
			RepositoryName: aws.String(repo.repository), ImageManifest: aws.String(manifest), ImageTag: aws.String(tag),
		})
		if err != nil {
			t.Fatal(err)
		}

		repo.names[aws.ToString(out.Image.ImageId.ImageDigest)] = name

		return types.ImageIdentifier{ImageDigest: out.Image.ImageId.ImageDigest}
	}
	byTag := func(tag string) types.ImageIdentifier {
		return types.ImageIdentifier{ImageTag: aws.String(tag)}
	}

	a := put("a", repo.manifest("a"), "v1")
	put("a", repo.manifest("a"), "v2")
	b := put("b", repo.manifest("b"), "v3")
	index := put("index", fmt.Sprintf(`{"manifests":[{"digest":%q},{"digest":%q}]}`,
		aws.ToString(a.ImageDigest), aws.ToString(b.ImageDigest)), "multi")
	outer := put("outer", fmt.Sprintf(`{"manifests":[{"digest":%q}]}`, aws.ToString(index.ImageDigest)), "outer")

	result := map[string][]string{}
	remove := func(step string, ids ...types.ImageIdentifier) {
		t.Helper()

		out, err := client.BatchDeleteImage(t.Context(), &ecr.BatchDeleteImageInput{
			RepositoryName: aws.String(repo.repository), ImageIds: ids,
		})
		if err != nil {
			t.Fatal(err)
		}

		outcome := []string{}
		for _, id := range out.ImageIds {
			outcome = append(outcome, "deleted "+repo.render(id))
		}

		for _, failure := range out.Failures {
			outcome = append(outcome, fmt.Sprintf("%s %s", failure.FailureCode, repo.render(*failure.ImageId)))
		}

		result[step] = outcome
	}

	remove("1 a child by digest", a)
	remove("2 one of the two tags of a child", byTag("v1"))
	remove("3 the last tag of a child", byTag("v2"))
	remove("4 an index that another names", index)
	remove("5 an index that stays, and its children", index, a, b)
	result["6 images"] = repo.list(100)
	remove("7 every image at once", a, index, outer, b)
	result["8 images"] = repo.list(100)

	golden.New(t).Assert(t.Name(), result)
}

// A registryId names the registry to act on, so another one holds none of the
// repositories here.
func TestECR_RegistryID(t *testing.T) {
	client := newECRClient(t)
	ctx := t.Context()
	name := aws.String(createECRRepository(t, client, "test-ecr-registry-id"))
	other := aws.String("999999999999")
	own := aws.String("000000000000")
	policy := aws.String(`{"rules":[{"rulePriority":1,"selection":{"tagStatus":"any",` +
		`"countType":"imageCountMoreThan","countNumber":1},"action":{"type":"expire"}}]}`)

	result := map[string]any{}

	// The responses name the registry whether or not the request did.
	put, err := client.PutLifecyclePolicy(ctx, &ecr.PutLifecyclePolicyInput{
		RepositoryName: name, LifecyclePolicyText: policy,
	})
	if err != nil {
		t.Fatal(err)
	}

	got, err := client.GetLifecyclePolicy(ctx, &ecr.GetLifecyclePolicyInput{RepositoryName: name, RegistryId: own})
	if err != nil {
		t.Fatal(err)
	}

	result["put answers"] = aws.ToString(put.RegistryId)
	result["get answers"] = aws.ToString(got.RegistryId)

	_, err = client.GetLifecyclePolicy(ctx, &ecr.GetLifecyclePolicyInput{RepositoryName: name, RegistryId: other})
	result["GetLifecyclePolicy"] = ecrOutcome(t, err)

	_, err = client.PutLifecyclePolicy(ctx, &ecr.PutLifecyclePolicyInput{
		RepositoryName: name, RegistryId: other, LifecyclePolicyText: policy,
	})
	result["PutLifecyclePolicy"] = ecrOutcome(t, err)

	deleted, err := client.DeleteLifecyclePolicy(ctx, &ecr.DeleteLifecyclePolicyInput{RepositoryName: name})
	if err != nil {
		t.Fatal(err)
	}

	result["delete answers"] = aws.ToString(deleted.RegistryId)

	_, err = client.PutImage(ctx, &ecr.PutImageInput{
		RepositoryName: name, RegistryId: other, ImageManifest: aws.String("{}"),
	})
	result["PutImage"] = ecrOutcome(t, err)

	_, err = client.ListImages(ctx, &ecr.ListImagesInput{RepositoryName: name, RegistryId: other})
	result["ListImages"] = ecrOutcome(t, err)

	_, err = client.DeleteRepository(ctx, &ecr.DeleteRepositoryInput{RepositoryName: name, RegistryId: other})
	result["DeleteRepository"] = ecrOutcome(t, err)

	_, err = client.DescribeRepositories(ctx, &ecr.DescribeRepositoriesInput{
		RepositoryNames: []string{*name}, RegistryId: other,
	})
	result["DescribeRepositories by name"] = ecrOutcome(t, err)

	all, err := client.DescribeRepositories(ctx, &ecr.DescribeRepositoriesInput{RegistryId: other})
	if err != nil {
		t.Fatal(err)
	}

	result["repositories of another registry"] = len(all.Repositories)

	created := "test-ecr-registry-id-created"
	_, err = client.CreateRepository(ctx, &ecr.CreateRepositoryInput{
		RepositoryName: aws.String(created), RegistryId: other,
	})
	result["CreateRepository"] = ecrOutcome(t, err)
	cleanupECRRepository(t, client, created)

	golden.New(t).Assert(t.Name(), result)
}

// Scripts branch on the messages as well as the codes, and read the names in
// them.
func TestECR_ErrorMessages(t *testing.T) {
	client := newECRClient(t)
	ctx := t.Context()
	name := "test-ecr-messages"

	_, err := client.CreateRepository(ctx, &ecr.CreateRepositoryInput{
		RepositoryName: aws.String(name), ImageTagMutability: types.ImageTagMutabilityImmutable,
	})
	if err != nil {
		t.Fatal(err)
	}

	cleanupECRRepository(t, client, name)

	put := func(manifest, tag string) string {
		t.Helper()

		input := &ecr.PutImageInput{RepositoryName: aws.String(name), ImageManifest: aws.String(manifest)}
		if tag != "" {
			input.ImageTag = aws.String(tag)
		}

		_, err := client.PutImage(ctx, input)

		return ecrOutcome(t, err)
	}

	result := map[string]string{}
	result["push"] = put(`{"n":1}`, "v1")
	result["push again"] = put(`{"n":1}`, "v1")
	result["push again without a tag"] = put(`{"n":1}`, "")
	result["push to an immutable tag"] = put(`{"n":2}`, "v1")

	_, err = client.CreateRepository(ctx, &ecr.CreateRepositoryInput{RepositoryName: aws.String(name)})
	result["create again"] = ecrOutcome(t, err)

	_, err = client.DeleteRepository(ctx, &ecr.DeleteRepositoryInput{RepositoryName: aws.String(name)})
	result["delete with images"] = ecrOutcome(t, err)

	_, err = client.ListImages(ctx, &ecr.ListImagesInput{RepositoryName: aws.String(name + "-absent")})
	result["unknown repository"] = ecrOutcome(t, err)

	out, err := client.BatchGetImage(ctx, &ecr.BatchGetImageInput{
		RepositoryName: aws.String(name), ImageIds: []types.ImageIdentifier{{ImageTag: aws.String("absent")}},
	})
	if err != nil {
		t.Fatal(err)
	}

	for _, failure := range out.Failures {
		result["unknown image"] = fmt.Sprintf("%s: %s", failure.FailureCode, aws.ToString(failure.FailureReason))
	}

	golden.New(t).Assert(t.Name(), result)
}
