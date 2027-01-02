package cognito

import (
	"encoding/json"
	"testing"
)

// restored returns a store with the data that snapshot holds, as a version of
// kumo saved it.
func restored(t *testing.T, snapshot string) *MemoryStorage {
	t.Helper()

	store := NewMemoryStorage()
	if err := json.Unmarshal([]byte(snapshot), store); err != nil {
		t.Fatal(err)
	}

	return store
}

// Earlier versions saved the users whom an administrator created without a
// temporary password with none.
func TestAuthenticate_SavedWithoutPassword(t *testing.T) {
	t.Parallel()

	store := restored(t, `{
		"userPools": {"us-east-1_pool": {"ID": "us-east-1_pool"}},
		"userPoolClients": {"client": {"ClientID": "client", "UserPoolID": "us-east-1_pool"}},
		"users": {"us-east-1_pool": {"bob": {"Username": "bob", "UserPoolID": "us-east-1_pool", "UserStatus": "FORCE_CHANGE_PASSWORD"}}}
	}`)

	if _, err := store.Authenticate(t.Context(), "client", secondUsername, ""); err == nil {
		t.Error("a user saved without a password signed in without one")
	}
}
