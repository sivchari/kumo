package cloudwatchlogs

import (
	"fmt"
	"maps"
	"testing"

	"github.com/sivchari/kumo/internal/service"
	"github.com/sivchari/kumo/internal/storage"
)

const testGroupName = "/ecs/kumo-local/kumo"

func groupARN(s *MemoryStorage, name string) string {
	return fmt.Sprintf("arn:aws:logs:%s:%s:log-group:%s", s.region, service.AccountID(), name)
}

func TestTagMutationsPersistAcrossReload(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	ctx := t.Context()

	s1 := NewMemoryStorage(defaultBaseURL, WithDataDir(dir))

	if err := s1.CreateLogGroup(ctx, &CreateLogGroupRequest{
		LogGroupName: testGroupName,
		Tags:         map[string]string{"A": "1", "B": "2"},
	}); err != nil {
		t.Fatal(err)
	}

	// Flush the debounced snapshot after each mutation instead of calling
	// Close, which persists the final state on its own and would mask a
	// mutation that never scheduled a save.
	storage.FlushSnapshots()

	assertReloadedTags(t, dir, map[string]string{"A": "1", "B": "2"})

	if err := s1.Tag(ctx, testGroupName, map[string]string{"C": "3"}); err != nil {
		t.Fatal(err)
	}

	storage.FlushSnapshots()

	assertReloadedTags(t, dir, map[string]string{"A": "1", "B": "2", "C": "3"})

	if err := s1.Untag(ctx, groupARN(s1, testGroupName), []string{"A"}); err != nil {
		t.Fatal(err)
	}

	storage.FlushSnapshots()

	assertReloadedTags(t, dir, map[string]string{"B": "2", "C": "3"})
}

func assertReloadedTags(t *testing.T, dir string, want map[string]string) {
	t.Helper()

	got, err := NewMemoryStorage(defaultBaseURL, WithDataDir(dir)).ListTags(t.Context(), testGroupName)
	if err != nil {
		t.Fatal(err)
	}

	if !maps.Equal(got, want) {
		t.Fatalf("tags after reload: got %v, want %v", got, want)
	}
}
