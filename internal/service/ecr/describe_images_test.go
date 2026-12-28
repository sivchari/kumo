package ecr

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// repoRequest is the body of a request that names the repository alone.
const repoRequest = `{"repositoryName":"repo"}`

// call runs the handler on the request body and returns the response body.
func call(t *testing.T, handler http.HandlerFunc, body string) string {
	t.Helper()

	w := httptest.NewRecorder()
	handler(w, httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", strings.NewReader(body)))

	return w.Body.String()
}

// newServiceWithImage returns a service whose repository "repo" holds the
// image that the PutImage request body names.
func newServiceWithImage(t *testing.T, putImage string) *Service {
	t.Helper()

	svc := New(NewMemoryStorage())
	call(t, svc.CreateRepository, repoRequest)
	call(t, svc.PutImage, putImage)

	return svc
}

// ECR gives times with fractions, which order images pushed within a second.
func TestTimes_Milliseconds(t *testing.T) {
	t.Parallel()

	svc := newServiceWithImage(t, `{"repositoryName":"repo","imageManifest":"m"}`)
	call(t, svc.PutLifecyclePolicy, `{"repositoryName":"repo","lifecyclePolicyText":"{}"}`)

	store, ok := svc.storage.(*MemoryStorage)
	if !ok {
		t.Fatalf("storage = %T, want *MemoryStorage", svc.storage)
	}

	at := time.UnixMilli(1700000000123)

	store.mu.Lock()

	rd := store.Repositories["repo"]
	rd.Repository.CreatedAt, rd.LifecyclePolicyAt = at, at

	for _, img := range rd.Images {
		img.PushedAt = at
	}

	store.mu.Unlock()

	for field, response := range map[string]string{
		"imagePushedAt":   call(t, svc.DescribeImages, repoRequest),
		"createdAt":       call(t, svc.DescribeRepositories, `{}`),
		"lastEvaluatedAt": call(t, svc.GetLifecyclePolicy, repoRequest),
	} {
		if want := `"` + field + `":1700000000.123`; !strings.Contains(response, want) {
			t.Errorf("response = %s, want %s", response, want)
		}
	}
}

// PutImage and BatchGetImage report the media type that DescribeImages does.
func TestImageOutput_ManifestMediaType(t *testing.T) {
	t.Parallel()

	for name, test := range map[string]struct{ manifest, want string }{
		"declared": {`{\"mediaType\":\"own\"}`, "own"},
		"given":    {`{\"schemaVersion\":2}`, "given"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			svc := New(NewMemoryStorage())
			call(t, svc.CreateRepository, repoRequest)

			want := `"imageManifestMediaType":"` + test.want + `"`

			// The calls run in the order written, so BatchGetImage finds the image.
			for operation, response := range map[string]string{
				"PutImage": call(t, svc.PutImage, `{"repositoryName":"repo","imageTag":"v1",`+
					`"imageManifestMediaType":"given","imageManifest":"`+test.manifest+`"}`),
				"BatchGetImage": call(t, svc.BatchGetImage,
					`{"repositoryName":"repo","imageIds":[{"imageTag":"v1"}]}`),
			} {
				if !strings.Contains(response, want) {
					t.Errorf("%s response = %s, want %s", operation, response, want)
				}
			}
		})
	}
}

// All images are ACTIVE, as kumo archives none.
func TestListImages_ImageStatus(t *testing.T) {
	t.Parallel()

	const listed = `"listed"`

	svc := newServiceWithImage(t, `{"repositoryName":"repo","imageManifest":"m","imageTag":"listed"}`)

	for status, want := range map[string]string{
		"":           listed,
		"ACTIVE":     listed,
		"ANY":        listed,
		"ARCHIVED":   `"imageIds":[]`,
		"ACTIVATING": `"imageIds":[]`,
		"GONE":       errInvalidParameter,
	} {
		got := call(t, svc.ListImages, `{"repositoryName":"repo","filter":{"imageStatus":"`+status+`"}}`)
		if !strings.Contains(got, want) {
			t.Errorf("imageStatus %q: response = %s, want %s", status, got, want)
		}
	}
}

// The media type of a PutImage request stands for that of a manifest that has
// none.
func TestDescribeImages_PutImageManifestMediaType(t *testing.T) {
	t.Parallel()

	for name, test := range map[string]struct{ manifest, want string }{
		"manifestWithout": {`{\"schemaVersion\":2}`, `"imageManifestMediaType":"given"`},
		"manifestWith":    {`{\"mediaType\":\"own\"}`, `"imageManifestMediaType":"own"`},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			svc := newServiceWithImage(t,
				`{"repositoryName":"repo","imageManifestMediaType":"given","imageManifest":"`+test.manifest+`"}`)

			if got := call(t, svc.DescribeImages, repoRequest); !strings.Contains(got, test.want) {
				t.Errorf("response = %s, want %s", got, test.want)
			}
		})
	}
}

func TestDetail_ManifestKinds(t *testing.T) {
	t.Parallel()

	const (
		dockerType = "application/vnd.docker.distribution.manifest.v2+json"
		indexType  = "application/vnd.oci.image.index.v1+json"
		configType = "application/vnd.docker.container.image.v1+json"
	)

	docker := `{"mediaType":"` + dockerType + `","config":{"mediaType":"` + configType +
		`","size":10},"layers":[{"size":200},{"size":3000}]}`
	larger := `{"config":{"mediaType":"x","size":1},"layers":[{"size":9000}],"subject":{"digest":"sha256:s"}}`
	index := `{"manifests":[{"digest":"` + calculateDigest(docker) + `"},{"digest":"` +
		calculateDigest(larger) + `"},{"digest":"sha256:absent"}]}`
	nested := `{"mediaType":"` + indexType + `","manifests":[{"digest":"` + calculateDigest(index) + `"}]}`

	rd := &repositoryData{Images: map[string]*Image{}}
	for _, manifest := range []string{docker, larger, index} {
		rd.Images[calculateDigest(manifest)] = &Image{ImageManifest: manifest}
	}

	tests := map[string]struct {
		manifest                               string
		size                                   int64
		mediaType, artifactType, subjectDigest string
	}{
		"docker": {docker, 3210, dockerType, configType, ""},
		// OCI lets a manifest leave its media type out.
		"ociWithoutMediaType": {larger, 9001, "application/vnd.oci.image.manifest.v1+json", "x", "sha256:s"},
		"indexTakesLargest":   {index, 9001, indexType, "", ""},
		"indexOfIndex":        {nested, 9001, indexType, "", ""},
		"indexOfAbsent":       {`{"manifests":[{"digest":"sha256:absent"}]}`, 0, indexType, "", ""},
		"artifactType": {
			`{"mediaType":"` + dockerType + `","artifactType":"a","config":{"mediaType":"x"}}`, 0, dockerType, "a", "",
		},
		"notJSON":   {"manifest", 0, "", "", ""},
		"wrongType": {`{"mediaType":"m","layers":{}}`, 0, "", "", ""},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			got := rd.detail(&Image{ImageManifest: test.manifest})
			if got.ImageSizeInBytes != test.size || got.ImageManifestMediaType != test.mediaType ||
				got.ArtifactMediaType != test.artifactType || got.SubjectManifestDigest != test.subjectDigest {
				t.Errorf("detail = %+v, want size %d, media type %q, artifact type %q, subject %q",
					got, test.size, test.mediaType, test.artifactType, test.subjectDigest)
			}
		})
	}
}
