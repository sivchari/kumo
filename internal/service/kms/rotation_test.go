package kms

import (
	"encoding/json"
	"testing"
)

func TestKeyRotation_SurvivesPersistence(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	original := NewMemoryStorage()

	key, err := original.CreateKey(ctx, &CreateKeyRequest{})
	if err != nil {
		t.Fatalf("CreateKey: %v", err)
	}

	period := int32(180)
	if err := original.EnableKeyRotation(ctx, key.KeyID, &period); err != nil {
		t.Fatalf("EnableKeyRotation: %v", err)
	}

	data, err := json.Marshal(original)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}

	restored := NewMemoryStorage()
	if err := json.Unmarshal(data, restored); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}

	status, err := restored.GetKeyRotationStatus(ctx, key.KeyID)
	if err != nil {
		t.Fatalf("GetKeyRotationStatus: %v", err)
	}

	if !status.Enabled || status.PeriodInDays != period || status.NextRotationDate == nil {
		t.Errorf("restored status = %+v, want rotation enabled for %d days with a next rotation date", status, period)
	}
}
