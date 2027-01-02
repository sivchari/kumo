package kms

import "testing"

// The AWS SDK of the integration tests predates DryRunModifiers, so these
// requests are written by hand.
func TestDryRun_IgnoreCiphertext(t *testing.T) {
	t.Parallel()

	svc := New(NewMemoryStorage())
	keyID := createKeyViaAPI(t, svc)
	ignore := []string{dryRunModifierIgnoreCiphertext}

	tests := []struct {
		name   string
		action string
		body   any
		want   string
	}{
		{"decrypt", opDecrypt, &DecryptRequest{KeyID: keyID, DryRun: true, DryRunModifiers: ignore}, errDryRunOperation},
		{"decrypt without key", opDecrypt, &DecryptRequest{DryRun: true, DryRunModifiers: ignore}, errValidation},
		{"decrypt unknown key", opDecrypt, &DecryptRequest{KeyID: "missing", DryRun: true, DryRunModifiers: ignore}, errNotFound},
		// Without DryRun the modifier does nothing, so the ciphertext is due.
		{"decrypt without dry run", opDecrypt, &DecryptRequest{KeyID: keyID, DryRunModifiers: ignore}, errValidation},
		{"unknown modifier", opDecrypt, &DecryptRequest{KeyID: keyID, DryRun: true, DryRunModifiers: []string{"IGNORE_ALL"}}, errValidation},
		{"re-encrypt", "ReEncrypt", &ReEncryptRequest{SourceKeyID: keyID, DestinationKeyID: keyID, DryRun: true, DryRunModifiers: ignore}, errDryRunOperation},
		{"re-encrypt without source", "ReEncrypt", &ReEncryptRequest{DestinationKeyID: keyID, DryRun: true, DryRunModifiers: ignore}, errValidation},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := errorCodeOf(t, callKMS(t, svc, tt.action, tt.body)); got != tt.want {
				t.Errorf("%s = %s, want %s", tt.action, got, tt.want)
			}
		})
	}
}
