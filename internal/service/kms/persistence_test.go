package kms

import (
	"context"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

// restartValue is the tag value and context value expected back after a change
// or a restart.
const restartValue = "test"

// restartFixture is the state one storage writes to its data directory for
// another to load.
type restartFixture struct {
	dir string

	symmetric, pendingMaterial string
	ecc                        string
	external                   string
	blob                       []byte
	grantID                    string
	validTo                    time.Time

	tokenFixture *importFixture
}

// writeRestartFixture creates one of everything that has to outlive a restart
// and closes the storage.
func writeRestartFixture(t *testing.T) *restartFixture {
	t.Helper()

	ctx := context.Background()
	r := &restartFixture{dir: t.TempDir(), validTo: time.Now().Add(time.Hour)}
	storage := NewMemoryStorage(WithDataDir(r.dir))

	key, err := storage.CreateKey(ctx, &CreateKeyRequest{MultiRegion: true, Tags: []Tag{{TagKey: "env", TagValue: restartValue}}})
	if err != nil {
		t.Fatal(err)
	}

	r.symmetric = key.KeyID
	period := int32(180)

	if err := storage.EnableKeyRotation(ctx, r.symmetric, &period); err != nil {
		t.Fatal(err)
	}

	if err := storage.CreateAlias(ctx, "alias/restart", r.symmetric); err != nil {
		t.Fatal(err)
	}

	grant, _, err := storage.CreateGrant(ctx, r.symmetric, &CreateGrantParams{
		GranteePrincipal: testGranteeARN,
		Operations:       []string{opEncrypt},
		Constraints:      &GrantConstraints{EncryptionContextSubset: map[string]string{"purpose": restartValue}},
	})
	if err != nil {
		t.Fatal(err)
	}

	r.grantID = grant.GrantID

	// An imported key whose material pending rotation expires.
	material := newMaterialFixture(t, storage)
	material.importNew(nil)

	if r.blob, err = storage.Encrypt(ctx, material.keyID, []byte("before"), nil); err != nil {
		t.Fatal(err)
	}

	r.external = material.keyID
	r.pendingMaterial = material.importNew(&r.validTo)

	// An asymmetric key whose only material expires.
	ecc := newECCImportFixture(t, storage)
	if err := ecc.importMaterial(&r.validTo); err != nil {
		t.Fatal(err)
	}

	r.ecc = ecc.keyID

	// A key still waiting for its material, with the token to import it.
	r.tokenFixture = newImportFixture(t, storage)

	return r
}

// TestNewMemoryStorage_RestoresDataDir checks that a restarted kumo has what it
// had, and still expires imported key material.
func TestNewMemoryStorage_RestoresDataDir(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	r := writeRestartFixture(t)
	token, pub := r.tokenFixture.parameters()

	if err := r.tokenFixture.storage.Close(); err != nil {
		t.Fatal(err)
	}

	// The bubble lets the restored expiry timers run without waiting.
	synctest.Test(t, func(t *testing.T) {
		storage := NewMemoryStorage(WithDataDir(r.dir))
		defer func() {
			if err := storage.Close(); err != nil {
				t.Error(err)
			}
		}()

		requireRestoredState(t, storage, r)

		r.tokenFixture.storage = storage
		r.tokenFixture.t = t

		if err := r.tokenFixture.importWithToken(token, pub, nil); err != nil {
			t.Errorf("import with a token issued before the restart: %v", err)
		}

		if got := mustKey(t, storage, r.ecc).KeyState; got != KeyStateEnabled {
			t.Fatalf("restored asymmetric key state = %s, want %s", got, KeyStateEnabled)
		}

		time.Sleep(time.Until(r.validTo) + time.Minute)
		synctest.Wait()

		if got := mustKey(t, storage, r.ecc).KeyState; got != KeyStatePendingImport {
			t.Errorf("asymmetric key state after ValidTo = %s, want %s", got, KeyStatePendingImport)
		}

		// Material pending rotation is not permanently associated: it goes,
		// and the key stays usable.
		external := mustKey(t, storage, r.external)
		if external.materialByID(r.pendingMaterial) != nil || external.KeyState != KeyStateEnabled {
			t.Errorf("after ValidTo: state %s, materials %+v; want the pending material gone and the key enabled", external.KeyState, external.Materials)
		}

		got, _, err := storage.Decrypt(ctx, r.blob, nil, "")
		if err != nil || string(got) != "before" {
			t.Errorf("Decrypt after restart = %q, %v; want %q", got, err, "before")
		}
	})
}

// requireRestoredState checks what writeRestartFixture set on its symmetric key.
func requireRestoredState(t *testing.T, storage *MemoryStorage, r *restartFixture) {
	t.Helper()

	ctx := context.Background()

	key, err := storage.GetKey(ctx, "alias/restart")
	if err != nil {
		t.Fatal(err)
	}

	if key.KeyID != r.symmetric || key.Tags["env"] != restartValue || key.MultiRegionConfig == nil {
		t.Errorf("restored key = %+v, want %s with its tag and multi-Region configuration", key, r.symmetric)
	}

	status, err := storage.GetKeyRotationStatus(ctx, r.symmetric)
	if err != nil || !status.Enabled || status.PeriodInDays != 180 || status.NextRotationDate == nil {
		t.Errorf("restored rotation = %+v, %v; want enabled for 180 days", status, err)
	}

	grants, _, err := storage.ListGrants(ctx, r.symmetric, &ListGrantsFilter{}, GrantPage{Limit: defaultGrantPageSize})
	if err != nil || len(grants) != 1 || grants[0].GrantID != r.grantID || grants[0].Constraints.EncryptionContextSubset["purpose"] != restartValue {
		t.Errorf("restored grants = %+v, %v; want %s with its constraint", grants, err, r.grantID)
	}
}

// TestGetKey_ReturnsACopy checks that what a caller was given does not change
// under it when the key does.
func TestGetKey_ReturnsACopy(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	storage := NewMemoryStorage()
	created := newGrantTestKey(t, storage)

	before := mustKey(t, storage, created.KeyID)

	if _, err := storage.RotateKeyOnDemand(ctx, created.KeyID); err != nil {
		t.Fatal(err)
	}

	if err := storage.DisableKey(ctx, created.KeyID); err != nil {
		t.Fatal(err)
	}

	if !before.Enabled || len(before.Materials) != 1 || before.Materials[0].State != keyMaterialStateCurrent {
		t.Errorf("earlier copy = enabled %v, materials %+v; want it unchanged by a later rotation and disable", before.Enabled, before.Materials)
	}
}

// TestListGrants_ReturnsCopies checks that changing a listed grant does not
// change the stored one.
func TestListGrants_ReturnsCopies(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	storage := NewMemoryStorage()
	key := newGrantTestKey(t, storage)

	if _, _, err := storage.CreateGrant(ctx, key.KeyID, &CreateGrantParams{
		GranteePrincipal: testGranteeARN,
		Operations:       []string{opEncrypt},
		Constraints:      &GrantConstraints{EncryptionContextSubset: map[string]string{"purpose": restartValue}},
	}); err != nil {
		t.Fatal(err)
	}

	list := func() *Grant {
		grants, _, err := storage.ListGrants(ctx, key.KeyID, &ListGrantsFilter{}, GrantPage{Limit: defaultGrantPageSize})
		if err != nil || len(grants) != 1 {
			t.Fatalf("ListGrants = %+v, %v; want one grant", grants, err)
		}

		return grants[0]
	}

	first := list()
	first.Name = "changed"
	first.Constraints.EncryptionContextSubset["purpose"] = "changed"

	if got := list(); got.Name != "" || got.Constraints.EncryptionContextSubset["purpose"] != restartValue {
		t.Errorf("stored grant = %+v (constraints %v), want it unchanged", got, got.Constraints.EncryptionContextSubset)
	}
}

// TestNewMemoryStorage_Region checks that keys and aliases are named in the
// region kumo is configured with and in its partition, and that those ARNs name
// them again.
func TestNewMemoryStorage_Region(t *testing.T) {
	tests := []struct{ region, prefix string }{
		{"eu-west-1", "arn:aws:kms:eu-west-1:"},
		{"cn-north-1", "arn:aws-cn:kms:cn-north-1:"},
		{"us-gov-west-1", "arn:aws-us-gov:kms:us-gov-west-1:"},
	}

	for _, tt := range tests {
		t.Run(tt.region, func(t *testing.T) {
			t.Setenv("AWS_DEFAULT_REGION", tt.region)

			storage := NewMemoryStorage()
			key := newGrantTestKey(t, storage)

			if err := storage.CreateAlias(t.Context(), "alias/region", key.Arn); err != nil {
				t.Fatalf("CreateAlias by key ARN: %v", err)
			}

			aliases, _, err := storage.ListAliases(t.Context(), key.Arn, 0, "")
			if err != nil || len(aliases) != 1 {
				t.Fatalf("ListAliases by key ARN = %v, %v; want one alias", aliases, err)
			}

			for _, arn := range []string{key.Arn, aliases[0].AliasArn} {
				if !strings.HasPrefix(arn, tt.prefix) {
					t.Errorf("ARN = %q, want the prefix %q", arn, tt.prefix)
				}

				if got := mustKey(t, storage, arn); got.KeyID != key.KeyID {
					t.Errorf("key named by %q = %s, want %s", arn, got.KeyID, key.KeyID)
				}
			}
		})
	}
}
