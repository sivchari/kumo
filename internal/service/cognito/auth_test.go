package cognito

import (
	"encoding/json"
	"errors"
	"slices"
	"testing"
	"time"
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

// Earlier versions kept no units and took the access and ID token validity as
// minutes.
func TestTokenValidity_SavedWithoutUnits(t *testing.T) {
	t.Parallel()

	store := restored(t, `{
		"userPoolClients": {"client": {"ClientID": "client", "UserPoolID": "us-east-1_pool",
			"AccessTokenValidity": 60, "IDTokenValidity": 5, "RefreshTokenValidity": 30}}
	}`)

	client, err := store.GetUserPoolClientByID(t.Context(), "client")
	if err != nil {
		t.Fatal(err)
	}

	access, id, refresh := client.accessTokenLifetime(), client.idTokenLifetime(), client.refreshTokenLifetime()
	if access != time.Hour || id != 5*time.Minute || refresh != 30*24*time.Hour {
		t.Errorf("token lifetimes = %v, %v, %v, want 1h0m0s, 5m0s and 30 days", access, id, refresh)
	}
}

// A refresh token is good across a restart of kumo and only for as long as the
// client says.
func TestRefreshAuth_Lifetime(t *testing.T) {
	t.Parallel()

	expiring := func(expires time.Time) *MemoryStorage {
		return restored(t, `{
			"userPools": {"us-east-1_pool": {"ID": "us-east-1_pool"}},
			"userPoolClients": {"client": {"ClientID": "client", "UserPoolID": "us-east-1_pool"}},
			"users": {"us-east-1_pool": {"bob": {"Username": "bob", "UserPoolID": "us-east-1_pool", "Sub": "sub"}}},
			"refreshTokens": {"token": {"UserPoolID": "us-east-1_pool", "ClientID": "client",
				"Username": "bob", "Sub": "sub", "Expires": "`+expires.Format(time.RFC3339)+`"}}
		}`)
	}

	if _, err := expiring(time.Now().Add(time.Hour)).RefreshAuth(t.Context(), testClientName, "token"); err != nil {
		t.Errorf("a saved refresh token was refused: %v", err)
	}

	if _, err := expiring(time.Now().Add(-time.Hour)).RefreshAuth(t.Context(), testClientName, "token"); err == nil {
		t.Error("an expired refresh token was taken")
	}
}

// Earlier versions marked a temporary password RESET_REQUIRED, and such a user
// still has to choose their own.
func TestAuthenticate_SavedResetRequired(t *testing.T) {
	t.Parallel()

	store := restored(t, `{
		"userPools": {"us-east-1_pool": {"ID": "us-east-1_pool"}},
		"userPoolClients": {"client": {"ClientID": "client", "UserPoolID": "us-east-1_pool"}},
		"users": {"us-east-1_pool": {"bob": {"Username": "bob", "UserPoolID": "us-east-1_pool", "Enabled": true,
			"Password": "Passw0rd!", "UserStatus": "RESET_REQUIRED"}}}
	}`)

	authCtx, err := store.Authenticate(t.Context(), testClientName, secondUsername, testPassword)
	if err != nil {
		t.Fatal(err)
	}

	if authCtx.Challenge == nil || authCtx.Challenge.Name != ChallengeNewPasswordRequired {
		t.Errorf("challenge = %+v, want NEW_PASSWORD_REQUIRED", authCtx.Challenge)
	}
}

// A reset by an administrator is saved as RESET_REQUIRED too, and stays one.
func TestAuthenticate_SavedAdminReset(t *testing.T) {
	t.Parallel()

	store := restored(t, `{
		"userPools": {"us-east-1_pool": {"ID": "us-east-1_pool"}},
		"userPoolClients": {"client": {"ClientID": "client", "UserPoolID": "us-east-1_pool"}},
		"users": {"us-east-1_pool": {"bob": {"Username": "bob", "UserPoolID": "us-east-1_pool", "Enabled": true,
			"UserStatus": "RESET_REQUIRED", "ResetDemanded": true}}}
	}`)

	_, err := store.Authenticate(t.Context(), testClientName, secondUsername, testPassword)

	var refused *ServiceError
	if !errors.As(err, &refused) || refused.Code != errPasswordResetRequired {
		t.Errorf("error = %v, want %s", err, errPasswordResetRequired)
	}
}

// Earlier versions kept among the attributes a sub that a request chose, which
// was reported in place of the one that the user's tokens carry.
func TestUserAttributes_SavedWithChosenSub(t *testing.T) {
	t.Parallel()

	store := restored(t, `{
		"users": {"us-east-1_pool": {"bob": {"Username": "bob", "UserPoolID": "us-east-1_pool", "Sub": "real",
			"Attributes": [{"Name": "sub", "Value": "chosen"}]}}}
	}`)

	user, err := store.AdminGetUser(t.Context(), "us-east-1_pool", secondUsername)
	if err != nil {
		t.Fatal(err)
	}

	want := []UserAttributeOutput{{Name: attrNameSub, Value: "real"}}
	if got := userAttributesOutput(user); !slices.Equal(got, want) {
		t.Errorf("attributes = %v, want %v", got, want)
	}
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

	if _, err := store.Authenticate(t.Context(), testClientName, secondUsername, ""); err == nil {
		t.Error("a user saved without a password signed in without one")
	}

	// SRP would otherwise prove knowledge of the empty password.
	if _, err := store.StartSRP(t.Context(), testClientName, secondUsername, "02"); err == nil {
		t.Error("a user saved without a password was challenged to prove it")
	}
}
