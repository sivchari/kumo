package kms

import "testing"

// Handlers read what storage returns after its lock is released, so a later
// request must not change it: that is a data race between two requests.
func TestMemoryStorage_ReturnsCopies(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	storage := NewMemoryStorage()
	created := newGrantTestKey(t, storage)
	other := newGrantTestKey(t, storage)

	if err := storage.CreateAlias(ctx, "alias/copies", created.KeyID); err != nil {
		t.Fatal(err)
	}

	aliases, _, err := storage.ListAliases(ctx, "", 0, "")
	if err != nil {
		t.Fatal(err)
	}

	read := mustKey(t, storage, created.KeyID)

	if err := storage.TagResource(ctx, created.KeyID, []Tag{{TagKey: "env", TagValue: "test"}}); err != nil {
		t.Fatal(err)
	}

	if err := storage.DisableKey(ctx, created.KeyID); err != nil {
		t.Fatal(err)
	}

	if err := storage.UpdateAlias(ctx, "alias/copies", other.KeyID); err != nil {
		t.Fatal(err)
	}

	if !created.Enabled {
		t.Error("the key CreateKey returned changed with DisableKey")
	}

	if len(read.Tags) != 0 {
		t.Errorf("the tags of the key GetKey returned changed with TagResource: %v", read.Tags)
	}

	if aliases[0].TargetKeyID != created.KeyID {
		t.Error("the alias ListAliases returned changed with UpdateAlias")
	}
}
