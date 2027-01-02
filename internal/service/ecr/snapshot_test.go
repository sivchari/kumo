package ecr

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"testing"
)

// singleTagSnapshot is a snapshot of a version that kept one tag an image. It
// could give a tag to several images: a push did not take it from the last one.
const singleTagSnapshot = `{"repositories":{"repo":{"repository":{"RepositoryName":"repo"},"images":{
	"sha256:old":{"ImageDigest":"sha256:old","ImageID":{"imageDigest":"sha256:old","imageTag":"latest"},
		"PushedAt":"2026-01-01T00:00:00Z"},
	"sha256:new":{"ImageDigest":"sha256:new","ImageID":{"imageDigest":"sha256:new","imageTag":"latest"},
		"PushedAt":"2026-01-02T00:00:00Z"},
	"sha256:one":{"ImageDigest":"sha256:one","ImageID":{"imageDigest":"sha256:one","imageTag":"v1"},
		"PushedAt":"2026-01-03T00:00:00Z"},
	"sha256:bare":{"ImageDigest":"sha256:bare","ImageID":{"imageDigest":"sha256:bare"},
		"PushedAt":"2026-01-04T00:00:00Z"}}}}}`

// laxSnapshot is a snapshot of a version that took any name, tag, manifest and
// lifecycle policy, and stored no setting that the request left out.
const laxSnapshot = `{"repositories":{"Bad Name!":{"repository":{"RepositoryName":"Bad Name!","RegistryID":"000000000000",
	"ImageScanningConfiguration":null,"EncryptionConfiguration":null},"lifecyclePolicyText":"policy",
	"images":{"sha256:aa":{"ImageDigest":"sha256:aa","ImageManifest":"not a manifest","Tags":["bad tag"]},
		"sha256:bb":{"ImageDigest":"sha256:bb","ImageManifest":"{\"manifests\":[{\"digest\":\"sha256:gone\"}]}"}}}}}`

// What earlier versions stored stays readable and deletable, and answers the
// default settings.
func TestMemoryStorage_LaxSnapshot(t *testing.T) {
	t.Parallel()

	svc := New(loadSnapshot(t, []byte(laxSnapshot)))
	name := `"repositoryName":"Bad Name!"`

	for request, want := range map[*struct {
		handler http.HandlerFunc
		body    string
	}][]string{
		{svc.DescribeRepositories, `{"repositoryNames":["Bad Name!"]}`}: {
			`"imageTagMutability":"MUTABLE"`, `"imageScanningConfiguration":{"scanOnPush":false}`,
			`"encryptionConfiguration":{"encryptionType":"AES256"}`,
		},
		{svc.BatchGetImage, `{` + name + `,"imageIds":[{"imageTag":"bad tag"}]}`}: {`"imageManifest":"not a manifest"`},
		{svc.GetLifecyclePolicy, `{` + name + `}`}:                                {`"lifecyclePolicyText":"policy"`},
		{svc.DescribeImages, `{` + name + `}`}:                                    {"sha256:aa", "sha256:bb"},
	} {
		got := call(t, request.handler, request.body)
		for _, part := range want {
			if !strings.Contains(got, part) {
				t.Errorf("response = %s, want %s", got, part)
			}
		}
	}

	got := call(t, svc.BatchDeleteImage, `{`+name+`,"imageIds":[{"imageTag":"bad tag"},{"imageDigest":"sha256:bb"}]}`)
	if strings.Contains(got, "failures") {
		t.Errorf("delete = %s, want no failures", got)
	}
}

// A restart from the data directory keeps everything the API reads back.
func TestMemoryStorage_Restart(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	before := New(NewMemoryStorage(WithDataDir(dir)))

	call(t, before.CreateRepository, `{"repositoryName":"repo","imageTagMutability":"IMMUTABLE_WITH_EXCLUSION",`+
		`"imageTagMutabilityExclusionFilters":[{"filter":"dev-*","filterType":"WILDCARD"}],`+
		`"imageScanningConfiguration":{"scanOnPush":true},`+
		`"encryptionConfiguration":{"encryptionType":"KMS","kmsKey":"key"},`+
		`"tags":[{"Key":"env","Value":"dev"},{"Key":"owner","Value":"a"}]}`)

	for _, tag := range []string{"v1", "v2"} {
		call(t, before.PutImage,
			`{"repositoryName":"repo","imageManifest":"{}","imageManifestMediaType":"given","imageTag":"`+tag+`"}`)
	}

	call(t, before.PutLifecyclePolicy, policyRequest)

	const arn = `{"resourceArn":"arn:aws:ecr:us-east-1:000000000000:repository/repo"}`

	read := func(svc *Service) []string {
		return []string{
			call(t, svc.ListTagsForResource, arn),
			call(t, svc.DescribeRepositories, `{}`),
			call(t, svc.DescribeImages, repoRequest),
			call(t, svc.BatchGetImage, `{"repositoryName":"repo","imageIds":[{"imageTag":"v2"}]}`),
			call(t, svc.GetLifecyclePolicy, repoRequest),
		}
	}
	want := read(before)

	if err := before.Close(); err != nil {
		t.Fatal(err)
	}

	if got := read(New(NewMemoryStorage(WithDataDir(dir)))); !slices.Equal(got, want) {
		t.Errorf("after a restart = %q, want %q", got, want)
	}
}

// A snapshot of one tag an image is still listed by its tags, and versions
// that kept one tag an image dereference ImageID of every image they load, so a
// snapshot keeps writing the first tag of an image there.
func TestMemoryStorage_SingleTagSnapshot(t *testing.T) {
	t.Parallel()

	s := loadSnapshot(t, []byte(singleTagSnapshot))

	listed := []string{"sha256:bare ", "sha256:one v1", "sha256:new latest", "sha256:old "}
	if got := listedImages(t, s); !slices.Equal(got, listed) {
		t.Fatalf("images = %q, want %q", got, listed)
	}

	const moved = "moved"

	for _, push := range []struct{ manifest, tag string }{
		{`{"n":1}`, "b"}, {`{"n":1}`, "a"}, {`{"n":2}`, ""}, {`{"n":3}`, moved}, {`{"n":4}`, moved},
	} {
		if _, err := s.PutImage(t.Context(), "repo", push.manifest, push.tag); err != nil {
			t.Fatal(err)
		}
	}

	want := map[string]string{
		calculateDigest(`{"n":1}`): "a",
		calculateDigest(`{"n":2}`): "",
		calculateDigest(`{"n":3}`): "",
		calculateDigest(`{"n":4}`): moved,
		"sha256:old":               "",
		"sha256:new":               "latest",
		"sha256:one":               "v1",
		"sha256:bare":              "",
	}
	if got := singleTags(t, s); !maps.Equal(got, want) {
		t.Errorf("tags by digest = %q, want %q", got, want)
	}
}

// singleTags saves s and returns the tag of each image as a version that kept
// one tag an image reads it.
func singleTags(t *testing.T, s *MemoryStorage) map[string]string {
	t.Helper()

	data, err := s.MarshalJSON()
	if err != nil {
		t.Fatal(err)
	}

	var saved struct {
		Repositories map[string]struct {
			Images map[string]struct{ ImageID *ImageIdentifier } `json:"images"`
		} `json:"repositories"`
	}

	if err := json.Unmarshal(data, &saved); err != nil {
		t.Fatal(err)
	}

	tags := map[string]string{}

	for digest, image := range saved.Repositories["repo"].Images {
		if image.ImageID == nil || image.ImageID.ImageDigest != digest {
			t.Fatalf("image %s has the ImageID %v", digest, image.ImageID)
		}

		tags[digest] = image.ImageID.ImageTag
	}

	return tags
}

func loadSnapshot(t *testing.T, data []byte) *MemoryStorage {
	t.Helper()

	s := NewMemoryStorage()
	if err := s.UnmarshalJSON(data); err != nil {
		t.Fatal(err)
	}

	return s
}

// listedImages returns the entries of ListImages as "digest tag".
func listedImages(t *testing.T, s *MemoryStorage) []string {
	t.Helper()

	ids, _, err := s.ListImages(t.Context(), "repo", 0, "")
	if err != nil {
		t.Fatal(err)
	}

	listed := make([]string, len(ids))
	for i, id := range ids {
		listed[i] = fmt.Sprintf("%s %s", id.ImageDigest, id.ImageTag)
	}

	return listed
}
