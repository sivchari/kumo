package ssm

import (
	"slices"
	"testing"

	"github.com/sivchari/kumo/internal/storage"
)

func TestMemoryStorage_KeepsParametersAcrossRestart(t *testing.T) {
	// Not parallel: FlushSnapshots writes the pending snapshots of every storage.
	dir := t.TempDir()
	before := NewMemoryStorage(WithDataDir(dir))
	tags := []Tag{{Key: "env", Value: "dev"}}
	put := PutParameterRequest{Name: nameHost, Type: ParameterTypeSecureString, Value: "one", KeyID: "alias/mine", Tags: tags}

	if _, err := before.PutParameter(t.Context(), &put); err != nil {
		t.Fatal(err)
	}

	// What the background flush wrote is all that is left after a crash.
	storage.FlushSnapshots()

	after := NewMemoryStorage(WithDataDir(dir))

	got, err := after.GetParameter(t.Context(), nameHost)
	if err != nil {
		t.Fatal(err)
	}

	gotTags, err := after.ListTagsForResource(t.Context(), resourceTypeParameter, nameHost)
	if err != nil {
		t.Fatal(err)
	}

	if got.Value != "one" || got.KeyID != "alias/mine" || !slices.Equal(gotTags, tags) {
		t.Errorf("after restart: value %q, key %q, tags %v", got.Value, got.KeyID, gotTags)
	}

	// Closing the service saves what has not been flushed yet.
	put = PutParameterRequest{Name: nameHost, Value: "two", Overwrite: true}
	if _, err := after.PutParameter(t.Context(), &put); err != nil {
		t.Fatal(err)
	}

	if err := New(after).Close(); err != nil {
		t.Fatal(err)
	}

	if got, err = NewMemoryStorage(WithDataDir(dir)).GetParameter(t.Context(), nameHost); err != nil || got.Value != "two" {
		t.Errorf("after close: %+v, %v, want value two", got, err)
	}
}
