package kms

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestMultiRegionKey_SurvivesPersistence(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	original := NewMemoryStorage()

	key, err := original.CreateKey(ctx, &CreateKeyRequest{MultiRegion: true})
	if err != nil {
		t.Fatalf("CreateKey: %v", err)
	}

	if !strings.HasPrefix(key.KeyID, multiRegionKeyIDPrefix) {
		t.Errorf("KeyID = %q, want the %q prefix", key.KeyID, multiRegionKeyIDPrefix)
	}

	data, err := json.Marshal(original)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}

	restored := NewMemoryStorage()
	if err := json.Unmarshal(data, restored); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}

	got, err := restored.GetKey(ctx, key.KeyID)
	if err != nil {
		t.Fatalf("GetKey: %v", err)
	}

	assertPrimaryConfig(t, got)
}

func TestMultiRegionKey_BackfillsLegacyState(t *testing.T) {
	t.Parallel()

	legacy := []byte(`{"keys":{"mrk-legacy":{"KeyID":"mrk-legacy","Arn":"arn:aws:kms:us-east-1:000000000000:key/mrk-legacy","MultiRegion":true}},"aliases":{}}`)

	restored := NewMemoryStorage()
	if err := json.Unmarshal(legacy, restored); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}

	got, err := restored.GetKey(t.Context(), "mrk-legacy")
	if err != nil {
		t.Fatalf("GetKey: %v", err)
	}

	assertPrimaryConfig(t, got)
}

func TestKeyToMetadata_SingleRegionHasNoConfiguration(t *testing.T) {
	t.Parallel()

	key, err := NewMemoryStorage().CreateKey(t.Context(), &CreateKeyRequest{})
	if err != nil {
		t.Fatalf("CreateKey: %v", err)
	}

	if md := keyToMetadata(key); md.MultiRegion || md.MultiRegionConfig != nil {
		t.Errorf("metadata = %+v, want no multi-Region configuration", md)
	}
}

func assertPrimaryConfig(t *testing.T, key *Key) {
	t.Helper()

	cfg := keyToMetadata(key).MultiRegionConfig
	if cfg == nil {
		t.Fatal("MultiRegionConfiguration = nil, want PRIMARY")
	}

	if cfg.MultiRegionKeyType != multiRegionKeyTypePrimary {
		t.Errorf("MultiRegionKeyType = %q, want %q", cfg.MultiRegionKeyType, multiRegionKeyTypePrimary)
	}

	if cfg.PrimaryKey == nil || cfg.PrimaryKey.Arn != key.Arn || cfg.PrimaryKey.Region == "" {
		t.Errorf("PrimaryKey = %+v, want the key ARN %q and its region", cfg.PrimaryKey, key.Arn)
	}

	if cfg.ReplicaKeys == nil || len(cfg.ReplicaKeys) != 0 {
		t.Errorf("ReplicaKeys = %v, want an empty non-nil slice", cfg.ReplicaKeys)
	}
}
