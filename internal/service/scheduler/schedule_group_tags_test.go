package scheduler

import (
	"slices"
	"testing"
)

// The default group is made at startup: a restart must not remake it.
func TestNewMemoryStorage_KeepsTagsOfDefaultGroup(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	store := NewMemoryStorage(WithDataDir(dir))

	group, err := store.GetScheduleGroup(t.Context(), defaultGroupName)
	if err != nil {
		t.Fatalf("GetScheduleGroup: %v", err)
	}

	want := []Tag{{Key: "env", Value: "test"}}
	if err := store.TagResource(t.Context(), group.ARN, want); err != nil {
		t.Fatalf("TagResource: %v", err)
	}

	if err := store.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	got, err := NewMemoryStorage(WithDataDir(dir)).ListTagsForResource(t.Context(), group.ARN)
	if err != nil {
		t.Fatalf("ListTagsForResource: %v", err)
	}

	if !slices.Equal(got, want) {
		t.Errorf("tags after a restart = %v, want %v", got, want)
	}
}
