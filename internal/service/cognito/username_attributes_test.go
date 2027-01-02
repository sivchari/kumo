package cognito

import (
	"errors"
	"testing"
	"time"
)

const (
	testRegionName = "us-east-1"
	testAddress    = "user@example.com"
	testPassword   = "Passw0rd!"
	testNow        = 1_700_000_000
	testClientName = "client"
	testPoolName   = "pool"
	// secondUsername is a username in the form of no attribute.
	secondUsername = "bob"
)

// Earlier versions saved a user of a pool that signs users in by email address
// under the address, and not under their sub.
func TestUsernameAttributes_SavedUnderAddress(t *testing.T) {
	t.Parallel()

	store := restored(t, `{
		"userPools": {"us-east-1_pool": {"ID": "us-east-1_pool", "UsernameAttributes": ["email"]}},
		"userPoolClients": {"client": {"ClientID": "client", "UserPoolID": "us-east-1_pool"}},
		"users": {"us-east-1_pool": {"user@example.com": {"Username": "user@example.com", "UserPoolID": "us-east-1_pool",
			"Sub": "the-sub", "Enabled": true, "UserStatus": "CONFIRMED", "Password": "Passw0rd!",
			"Attributes": [{"Name": "email", "Value": "user@example.com"}]}}}
	}`)

	for _, username := range []string{testAddress, "the-sub"} {
		signedIn, err := store.Authenticate(t.Context(), testClientName, username, testPassword)
		if err != nil || signedIn.User.Username != testAddress {
			t.Errorf("Authenticate(%s) = %v, want the user saved under %s", username, err, testAddress)
		}
	}

	_, err := store.AdminCreateUser(t.Context(), &AdminCreateUserRequest{UserPoolID: "us-east-1_pool", Username: testAddress})

	var taken *ServiceError
	if !errors.As(err, &taken) || taken.Code != errUsernameExists {
		t.Errorf("AdminCreateUser(%s) = %v, want %s", testAddress, err, errUsernameExists)
	}
}

// Data saved by earlier versions can hold several users with one address.
func TestUsernameAttributes_OldestOfSeveral(t *testing.T) {
	t.Parallel()

	store := NewMemoryStorage()

	pool, err := store.CreateUserPool(t.Context(), &CreateUserPoolRequest{
		Region: testRegionName, PoolName: testPoolName, UsernameAttributes: []string{attrNameEmail},
	})
	if err != nil {
		t.Fatal(err)
	}

	add := func(username string, age time.Duration) {
		store.Users[pool.ID][username] = &User{
			Username: username, UserPoolID: pool.ID, UserCreateDate: time.Unix(testNow, 0).Add(-age),
			Attributes: []UserAttribute{{Name: attrNameEmail, Value: testAddress}},
		}
	}
	found := func() string {
		user, err := store.AdminGetUser(t.Context(), pool.ID, testAddress)
		if err != nil {
			t.Fatal(err)
		}

		return user.Username
	}

	for username, age := range map[string]time.Duration{"newest": time.Hour, "oldest": 3 * time.Hour, "older": 2 * time.Hour} {
		add(username, age)
	}

	if got := found(); got != "oldest" {
		t.Errorf("AdminGetUser(%s) found %s, want oldest", testAddress, got)
	}

	// The Username that a response reported keeps meaning its user.
	add(testAddress, time.Minute)

	if got := found(); got != testAddress {
		t.Errorf("AdminGetUser(%s) found %s, want the user of that Username", testAddress, got)
	}
}
