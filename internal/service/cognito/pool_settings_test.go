package cognito

import "testing"

const mfaOptional = "OPTIONAL"

// Earlier versions kept what SetUserPoolMfaConfig set apart from the pool.
func TestMfaConfiguration_SavedApartFromPool(t *testing.T) {
	t.Parallel()

	store := restored(t, `{
		"userPools": {"us-east-1_pool": {"ID": "us-east-1_pool"}},
		"mfaConfigs": {"us-east-1_pool": {"MfaConfiguration": "OPTIONAL"}}
	}`)

	pool, err := store.GetUserPool(t.Context(), "us-east-1_pool")
	if err != nil {
		t.Fatal(err)
	}

	config, err := store.GetUserPoolMfaConfig(t.Context(), "us-east-1_pool")
	if err != nil {
		t.Fatal(err)
	}

	if pool.MFAConfiguration != mfaOptional || config.MfaConfiguration != mfaOptional {
		t.Errorf("pool has MFA %q and its configuration %q, want %s",
			pool.MFAConfiguration, config.MfaConfiguration, mfaOptional)
	}
}
