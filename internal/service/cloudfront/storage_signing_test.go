package cloudfront

import (
	"bytes"
	"encoding/json"
	"errors"
	"testing"

	"github.com/sivchari/kumo/internal/storage"
)

// storedResources holds one resource of every kind the storage keeps.
type storedResources struct {
	dist          *Distribution
	invalidation  *Invalidation
	control       *OriginAccessControl
	cachePolicy   *CachePolicy
	headersPolicy *ResponseHeadersPolicy
	key           *PublicKey
	group         *KeyGroup
}

func createOneOfEach(t *testing.T, s *MemoryStorage) storedResources {
	t.Helper()

	ctx := t.Context()

	dist, err := s.CreateDistribution(ctx, &CreateDistributionRequest{
		CallerReference:      "restart",
		Origins:              &OriginsXML{Quantity: 1, Items: &OriginList{Origin: []OriginXML{{ID: "o", DomainName: oacTestPlainDomain}}}},
		DefaultCacheBehavior: &DefaultCacheBehaviorXML{TargetOriginID: "o"},
	})
	if err != nil {
		t.Fatalf("CreateDistribution: %v", err)
	}

	invalidation, err := s.CreateInvalidation(ctx, dist.ID, &CreateInvalidationRequest{CallerReference: "i", Paths: &PathsXML{Quantity: 1, Items: []string{"/*"}}})
	if err != nil {
		t.Fatalf("CreateInvalidation: %v", err)
	}

	control, err := s.CreateOriginAccessControl(ctx, validOAC("restart", oacOriginTypeS3))
	if err != nil {
		t.Fatalf("CreateOriginAccessControl: %v", err)
	}

	cachePolicy, err := s.CreateCachePolicy(ctx, validCachePolicy("restart"))
	if err != nil {
		t.Fatalf("CreateCachePolicy: %v", err)
	}

	headersPolicy, err := s.CreateResponseHeadersPolicy(ctx, validResponseHeadersPolicy("restart"))
	if err != nil {
		t.Fatalf("CreateResponseHeadersPolicy: %v", err)
	}

	key, err := s.CreatePublicKey(ctx, &PublicKeyConfig{CallerReference: "c", Name: "k", EncodedKey: "pem", Comment: "m"})
	if err != nil {
		t.Fatalf("CreatePublicKey: %v", err)
	}

	group, err := s.CreateKeyGroup(ctx, &KeyGroupConfig{Name: "g", Items: []string{key.ID}})
	if err != nil {
		t.Fatalf("CreateKeyGroup: %v", err)
	}

	return storedResources{dist, invalidation, control, cachePolicy, headersPolicy, key, group}
}

func TestMemoryStorage_KeepsStateAcrossRestart(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	dataDir := t.TempDir()
	first := NewMemoryStorage(WithDataDir(dataDir))
	want := createOneOfEach(t, first)

	if err := first.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	second := NewMemoryStorage(WithDataDir(dataDir))

	gotDist, err := second.GetDistribution(ctx, want.dist.ID)
	assertRestored(t, gotDist, want.dist, err)

	gotInvalidation, err := second.GetInvalidation(ctx, want.dist.ID, want.invalidation.ID)
	assertRestored(t, gotInvalidation, want.invalidation, err)

	gotControl, err := second.GetOriginAccessControl(ctx, want.control.ID)
	assertRestored(t, gotControl, want.control, err)

	gotCachePolicy, err := second.GetCachePolicy(ctx, want.cachePolicy.ID)
	assertRestored(t, gotCachePolicy, want.cachePolicy, err)

	gotHeadersPolicy, err := second.GetResponseHeadersPolicy(ctx, want.headersPolicy.ID)
	assertRestored(t, gotHeadersPolicy, want.headersPolicy, err)

	gotKey, err := second.GetPublicKey(ctx, want.key.ID)
	assertRestored(t, gotKey, want.key, err)

	gotGroup, err := second.GetKeyGroup(ctx, want.group.ID)
	assertRestored(t, gotGroup, want.group, err)

	var inUse *Error
	if err := second.DeletePublicKey(ctx, want.key.ID); !errors.As(err, &inUse) || inUse.Code != errPublicKeyInUse {
		t.Errorf("DeletePublicKey = %v, want %s", err, errPublicKeyInUse)
	}
}

// Every change has to reach the disk without a Close, which a killed process
// does not run.
func TestMemoryStorage_SavesEverySigningChange(t *testing.T) {
	t.Parallel()

	dataDir := t.TempDir()
	s := NewMemoryStorage(WithDataDir(dataDir))
	closeAtEnd(t, s)

	saved := func() *MemoryStorage {
		storage.FlushSnapshots()

		return NewMemoryStorage(WithDataDir(dataDir))
	}

	key, err := s.CreatePublicKey(t.Context(), &PublicKeyConfig{CallerReference: "c", Name: "k"})
	if err != nil {
		t.Fatalf("CreatePublicKey: %v", err)
	}

	if got := saved().ListPublicKeys(t.Context()); len(got) != 1 {
		t.Fatalf("public keys after create = %d, want 1", len(got))
	}

	group, err := s.CreateKeyGroup(t.Context(), &KeyGroupConfig{Name: "g", Items: []string{key.ID}})
	if err != nil {
		t.Fatalf("CreateKeyGroup: %v", err)
	}

	if got := saved().ListKeyGroups(t.Context()); len(got) != 1 {
		t.Fatalf("key groups after create = %d, want 1", len(got))
	}

	if err := s.DeleteKeyGroup(t.Context(), group.ID); err != nil {
		t.Fatalf("DeleteKeyGroup: %v", err)
	}

	if got := saved().ListKeyGroups(t.Context()); len(got) != 0 {
		t.Fatalf("key groups after delete = %d, want 0", len(got))
	}

	if err := s.DeletePublicKey(t.Context(), key.ID); err != nil {
		t.Fatalf("DeletePublicKey: %v", err)
	}

	if got := saved().ListPublicKeys(t.Context()); len(got) != 0 {
		t.Fatalf("public keys after delete = %d, want 0", len(got))
	}
}

// closeAtEnd closes s when the test ends, so that no scheduled save outlives
// its directory.
func closeAtEnd(t *testing.T, s *MemoryStorage) {
	t.Helper()

	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Errorf("close: %v", err)
		}
	})
}

// assertRestored checks that a resource read back after a restart is the one
// that was created.
func assertRestored(t *testing.T, got, want any, err error) {
	t.Helper()

	if err != nil {
		t.Errorf("read after restart: %v", err)

		return
	}

	gotJSON, err := json.Marshal(got)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}

	wantJSON, err := json.Marshal(want)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}

	if !bytes.Equal(gotJSON, wantJSON) {
		t.Errorf("got %s, want %s", gotJSON, wantJSON)
	}
}
