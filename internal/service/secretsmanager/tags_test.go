package secretsmanager

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

func TestValidateTags(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		tags    []Tag
		wantErr bool
	}{
		{name: "empty", tags: nil},
		{name: "plain", tags: []Tag{{Key: tagKeyEnv, Value: "dev"}}},
		{name: "empty value is allowed", tags: []Tag{{Key: tagKeyEnv}}},
		{name: "empty key", tags: []Tag{{Key: ""}}, wantErr: true},
		{name: "key too long", tags: []Tag{{Key: strings.Repeat("k", 129)}}, wantErr: true},
		{name: "value too long", tags: []Tag{{Key: "k", Value: strings.Repeat("v", 257)}}, wantErr: true},
		{name: "multibyte at the limits", tags: []Tag{{Key: strings.Repeat("é", 128), Value: strings.Repeat("é", 256)}}},
		{name: "multibyte key too long", tags: []Tag{{Key: strings.Repeat("é", 129)}}, wantErr: true},
		{name: "reserved prefix", tags: []Tag{{Key: "AWS:created-by"}}, wantErr: true},
		{name: "duplicate key", tags: []Tag{{Key: "a"}, {Key: "a"}}, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			err := validateTags(tt.tags)
			if (err != nil) != tt.wantErr {
				t.Fatalf("validateTags() error = %v, wantErr %v", err, tt.wantErr)
			}

			if err == nil {
				return
			}

			var sErr *SecretError
			if !errors.As(err, &sErr) || sErr.Code != errInvalidParameter {
				t.Errorf("error = %v, want %s", err, errInvalidParameter)
			}
		})
	}
}

func TestValidateTags_TooMany(t *testing.T) {
	t.Parallel()

	tags := make([]Tag, 0, maxTagsPerSecret+1)
	for i := range maxTagsPerSecret + 1 {
		tags = append(tags, Tag{Key: strings.Repeat("k", 1) + string(rune('A'+i/26)) + string(rune('a'+i%26))})
	}

	if err := validateTags(tags[:maxTagsPerSecret]); err != nil {
		t.Fatalf("%d tags rejected: %v", maxTagsPerSecret, err)
	}

	if err := validateTags(tags); err == nil {
		t.Fatalf("%d tags accepted, want an error", len(tags))
	}
}

func TestTagResource_MergeAndUntag(t *testing.T) {
	t.Parallel()

	const changed = "changed"

	store := NewMemoryStorage("")
	newTestSecret(t, store)

	if err := store.TagResource(t.Context(), testName, []Tag{{Key: "a", Value: "1"}, {Key: "b", Value: "2"}}); err != nil {
		t.Fatal(err)
	}

	// An existing key takes the new value; a new key is appended.
	if err := store.TagResource(t.Context(), testName, []Tag{{Key: "a", Value: changed}, {Key: "c", Value: "3"}}); err != nil {
		t.Fatal(err)
	}

	got, err := store.DescribeSecret(t.Context(), testName)
	if err != nil {
		t.Fatal(err)
	}

	want := []Tag{{Key: "a", Value: changed}, {Key: "b", Value: "2"}, {Key: "c", Value: "3"}}
	if !slices.Equal(got.Tags, want) {
		t.Errorf("tags = %v, want %v", got.Tags, want)
	}

	if err := store.UntagResource(t.Context(), testName, []string{"b", nameMissing}); err != nil {
		t.Fatal(err)
	}

	got, err = store.DescribeSecret(t.Context(), testName)
	if err != nil {
		t.Fatal(err)
	}

	want = []Tag{{Key: "a", Value: changed}, {Key: "c", Value: "3"}}
	if !slices.Equal(got.Tags, want) {
		t.Errorf("tags after untag = %v, want %v", got.Tags, want)
	}
}

func TestTagResource_ScheduledForDeletion(t *testing.T) {
	t.Parallel()

	store := NewMemoryStorage("")
	newTestSecret(t, store)

	if _, err := store.DeleteSecret(t.Context(), testName, 7, false); err != nil {
		t.Fatal(err)
	}

	err := store.TagResource(t.Context(), testName, []Tag{{Key: "a"}})

	var sErr *SecretError
	if !errors.As(err, &sErr) || sErr.Code != errInvalidRequest {
		t.Fatalf("TagResource on a deleted secret: err = %v, want %s", err, errInvalidRequest)
	}

	if _, err := store.RestoreSecret(t.Context(), testName); err != nil {
		t.Fatal(err)
	}

	if err := store.TagResource(t.Context(), testName, []Tag{{Key: "a"}}); err != nil {
		t.Fatalf("TagResource after restore: %v", err)
	}
}
