package cognito

import (
	"errors"
	"testing"
)

// TestRestart checks that a service started again on the same data directory
// has what the one before it had, and signs with the same key.
func TestRestart(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	store := NewMemoryStorage(WithDataDir(dir))

	pool, err := store.CreateUserPool(t.Context(), &CreateUserPoolRequest{Region: testRegionName, PoolName: "kept"})
	if err != nil {
		t.Fatal(err)
	}

	client, err := store.CreateUserPoolClient(t.Context(), &CreateUserPoolClientRequest{
		UserPoolID: pool.ID, ClientName: testClientName,
	})
	if err != nil {
		t.Fatal(err)
	}

	_, signUpErr := store.SignUp(t.Context(), &SignUpRequest{
		ClientID: client.ClientID, Username: secondUsername, Password: testPassword,
	})
	confirmed, createErr := store.AdminCreateUser(t.Context(), &AdminCreateUserRequest{UserPoolID: pool.ID, Username: testAddress})
	passwordErr := store.AdminSetUserPassword(t.Context(), &AdminSetUserPasswordRequest{
		UserPoolID: pool.ID, Username: testAddress, Password: testPassword, Permanent: true,
	})
	mfaErr := store.SetUserPoolMfaConfig(t.Context(), pool.ID, &MfaConfig{MfaConfiguration: mfaOptional})
	key, kid, keyErr := store.SigningPublicKey(t.Context(), pool.ID)

	if err := errors.Join(signUpErr, createErr, passwordErr, mfaErr, keyErr, New(store).Close()); err != nil {
		t.Fatal(err)
	}

	restarted := NewMemoryStorage(WithDataDir(dir))

	auth, err := restarted.Authenticate(t.Context(), client.ClientID, testAddress, testPassword)
	if err != nil {
		t.Fatalf("signing in after a restart: %v", err)
	}

	if auth.Pool.Name != pool.Name || auth.User.Sub != confirmed.Sub {
		t.Errorf("after a restart, pool %q and sub %q, want %q and %q",
			auth.Pool.Name, auth.User.Sub, pool.Name, confirmed.Sub)
	}

	keyAfter, kidAfter, err := restarted.SigningPublicKey(t.Context(), pool.ID)
	if err != nil {
		t.Fatal(err)
	}

	if kidAfter != kid || !key.Equal(keyAfter) {
		t.Errorf("after a restart, the pool signs with key %s, want %s", kidAfter, kid)
	}

	if cfg, err := restarted.GetUserPoolMfaConfig(t.Context(), pool.ID); err != nil || cfg.MfaConfiguration != mfaOptional {
		t.Errorf("after a restart, MFA configuration = %+v, %v", cfg, err)
	}

	if err := restarted.ConfirmSignUp(t.Context(), client.ClientID, secondUsername, "000000"); err == nil {
		t.Error("after a restart, a wrong confirmation code was accepted")
	}
}
