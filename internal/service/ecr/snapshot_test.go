package ecr

import (
	"fmt"
	"slices"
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

func TestMemoryStorage_LoadsSingleTagSnapshot(t *testing.T) {
	t.Parallel()

	want := []string{"sha256:bare ", "sha256:one v1", "sha256:new latest", "sha256:old "}

	loaded := loadSnapshot(t, []byte(singleTagSnapshot))
	if got := listedImages(t, loaded); !slices.Equal(got, want) {
		t.Fatalf("images = %q, want %q", got, want)
	}

	saved, err := loaded.MarshalJSON()
	if err != nil {
		t.Fatal(err)
	}

	if got := listedImages(t, loadSnapshot(t, saved)); !slices.Equal(got, want) {
		t.Errorf("images after saving and loading = %q, want %q", got, want)
	}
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
