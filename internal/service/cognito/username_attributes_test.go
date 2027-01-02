package cognito

import (
	"testing"
	"time"
)

const (
	testRegionName = "us-east-1"
	testAddress    = "user@example.com"
	testPassword   = "Passw0rd!"
	testNow        = 1_700_000_000
	testClientName = "client"
	// secondUsername is a username in the form of no attribute.
	secondUsername = "bob"
)

// Data saved by earlier versions can hold several users with one address.
func TestUsernameAttributes_OldestOfSeveral(t *testing.T) {
	t.Parallel()

	store := NewMemoryStorage()

	pool, err := store.CreateUserPool(t.Context(), &CreateUserPoolRequest{
		Region: testRegionName, PoolName: "pool", UsernameAttributes: []string{attrNameEmail},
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
