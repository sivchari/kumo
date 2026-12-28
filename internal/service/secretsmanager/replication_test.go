package secretsmanager

import (
	"errors"
	"slices"
	"testing"
)

const (
	regionTokyo   = "ap-northeast-1"
	regionIreland = "eu-west-1"
	replicaKMSKey = "alias/replica"
)

func TestValidateReplicaRegions(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		replicas []ReplicaRegion
		wantErr  bool
	}{
		{name: "none"},
		{name: "two regions", replicas: []ReplicaRegion{{Region: regionTokyo}, {Region: regionIreland}}},
		{name: "partition region", replicas: []ReplicaRegion{{Region: "us-gov-west-1"}}},
		{name: "empty region", replicas: []ReplicaRegion{{}}, wantErr: true},
		{name: "malformed region", replicas: []ReplicaRegion{{Region: "Tokyo"}}, wantErr: true},
		{name: "primary region", replicas: []ReplicaRegion{{Region: defaultRegion}}, wantErr: true},
		{name: "repeated region", replicas: []ReplicaRegion{{Region: regionTokyo}, {Region: regionTokyo}}, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			err := validateReplicaRegions(tt.replicas, defaultRegion)
			if !tt.wantErr {
				if err != nil {
					t.Fatalf("validateReplicaRegions() error = %v, want none", err)
				}

				return
			}

			assertSecretError(t, err, errInvalidParameter)
		})
	}
}

// The message is the one AWS answers CreateSecret with.
func TestCreateSecret_ReplicaInOwnRegion(t *testing.T) {
	t.Parallel()

	_, err := NewMemoryStorage("").CreateSecret(t.Context(), &CreateSecretRequest{
		Name:              testName,
		SecretString:      testValue,
		AddReplicaRegions: []ReplicaRegion{{Region: primaryRegion()}},
	})

	var sErr *SecretError
	if !errors.As(err, &sErr) || sErr.Code != errInvalidParameter || sErr.Message != "Invalid replica region." {
		t.Fatalf("CreateSecret() error = %v, want %s: Invalid replica region.", err, errInvalidParameter)
	}
}

func TestReplicateSecretToRegions_AddUpdateRemove(t *testing.T) {
	t.Parallel()

	store := NewMemoryStorage("")
	secret := newTestSecret(t, store)

	if secret.PrimaryRegion != "" || len(secret.ReplicationStatus) != 0 {
		t.Fatalf("new secret is already replicated: %q %v", secret.PrimaryRegion, secret.ReplicationStatus)
	}

	if _, err := store.ReplicateSecretToRegions(t.Context(), testName, []ReplicaRegion{{Region: regionTokyo}, {Region: regionIreland}}); err != nil {
		t.Fatal(err)
	}

	// A Region that already has a replica takes the new key and is not repeated.
	got, err := store.ReplicateSecretToRegions(t.Context(), testName, []ReplicaRegion{{Region: regionTokyo, KmsKeyID: replicaKMSKey}})
	if err != nil {
		t.Fatal(err)
	}

	if got.PrimaryRegion != got.region() || got.PrimaryRegion == "" {
		t.Errorf("PrimaryRegion = %q, want %q", got.PrimaryRegion, got.region())
	}

	want := []ReplicationStatus{
		{Region: regionTokyo, KmsKeyID: replicaKMSKey, Status: replicationInSync},
		{Region: regionIreland, KmsKeyID: defaultReplicaKMS, Status: replicationInSync},
	}
	if !slices.Equal(got.ReplicationStatus, want) {
		t.Errorf("replicas = %v, want %v", got.ReplicationStatus, want)
	}

	// us-west-2 has no replica and is ignored.
	got, err = store.RemoveRegionsFromReplication(t.Context(), testName, []string{regionTokyo, "us-west-2"})
	if err != nil {
		t.Fatal(err)
	}

	if !slices.Equal(got.ReplicationStatus, want[1:]) {
		t.Errorf("replicas after removal = %v, want %v", got.ReplicationStatus, want[1:])
	}
}

func TestReplication_SecretState(t *testing.T) {
	t.Parallel()

	store := NewMemoryStorage("")
	replicas := []ReplicaRegion{{Region: regionTokyo}}

	_, err := store.ReplicateSecretToRegions(t.Context(), nameMissing, replicas)
	assertSecretError(t, err, errResourceNotFound)

	_, err = store.RemoveRegionsFromReplication(t.Context(), nameMissing, []string{regionTokyo})
	assertSecretError(t, err, errResourceNotFound)

	newTestSecret(t, store)

	if _, err := store.DeleteSecret(t.Context(), testName, minRecoveryWindow, false); err != nil {
		t.Fatal(err)
	}

	_, err = store.ReplicateSecretToRegions(t.Context(), testName, replicas)
	assertSecretError(t, err, errInvalidRequest)

	_, err = store.RemoveRegionsFromReplication(t.Context(), testName, []string{regionTokyo})
	assertSecretError(t, err, errInvalidRequest)
}

func TestDeleteSecret_WithReplicas(t *testing.T) {
	t.Parallel()

	store := NewMemoryStorage("")
	newTestSecret(t, store)

	if _, err := store.ReplicateSecretToRegions(t.Context(), testName, []ReplicaRegion{{Region: regionTokyo}}); err != nil {
		t.Fatal(err)
	}

	for _, force := range []bool{false, true} {
		_, err := store.DeleteSecret(t.Context(), testName, 0, force)
		assertSecretError(t, err, errInvalidRequest)
	}

	if _, err := store.RemoveRegionsFromReplication(t.Context(), testName, []string{regionTokyo}); err != nil {
		t.Fatal(err)
	}

	if _, err := store.DeleteSecret(t.Context(), testName, 0, true); err != nil {
		t.Fatalf("DeleteSecret without replicas: %v", err)
	}
}

func TestCreateSecret_InvalidReplicaRegion(t *testing.T) {
	t.Parallel()

	store := NewMemoryStorage("")

	_, err := store.CreateSecret(t.Context(), &CreateSecretRequest{
		Name:              testName,
		SecretString:      testValue,
		AddReplicaRegions: []ReplicaRegion{{Region: "Tokyo"}},
	})
	assertSecretError(t, err, errInvalidParameter)

	_, err = store.DescribeSecret(t.Context(), testName)
	assertSecretError(t, err, errResourceNotFound)
}
