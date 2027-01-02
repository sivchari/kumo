package kms

import (
	"encoding/json"
	"testing"
)

func TestMultiRegionKey_BackfillsLegacyState(t *testing.T) {
	t.Parallel()

	legacy := []byte(`{"keys":{"mrk-legacy":{"KeyID":"mrk-legacy","Arn":"arn:aws:kms:us-east-1:000000000000:key/mrk-legacy","MultiRegion":true}},"aliases":{}}`)

	restored := NewMemoryStorage()
	if err := json.Unmarshal(legacy, restored); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}

	key, err := restored.GetKey(t.Context(), "mrk-legacy")
	if err != nil {
		t.Fatalf("GetKey: %v", err)
	}

	cfg := keyToMetadata(key).MultiRegionConfig
	if cfg == nil {
		t.Fatal("MultiRegionConfiguration = nil, want PRIMARY")
	}

	if cfg.MultiRegionKeyType != multiRegionKeyTypePrimary || cfg.PrimaryKey == nil || cfg.PrimaryKey.Arn != key.Arn || cfg.PrimaryKey.Region == "" {
		t.Errorf("MultiRegionConfiguration = %+v, want a primary key %q in a region", cfg, key.Arn)
	}

	if cfg.ReplicaKeys == nil || len(cfg.ReplicaKeys) != 0 {
		t.Errorf("ReplicaKeys = %v, want an empty non-nil slice", cfg.ReplicaKeys)
	}
}
