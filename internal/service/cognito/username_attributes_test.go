package cognito

import (
	"errors"
	"slices"
	"testing"
	"time"
)

const (
	testAddress  = "user@example.com"
	testPassword = "Passw0rd!"
)

// newPoolTaking returns a store with a pool that signs users in by attribute,
// and the ID of a client of it.
func newPoolTaking(t *testing.T, attribute string) (store *MemoryStorage, poolID, clientID string) {
	t.Helper()

	store = NewMemoryStorage()

	pool, err := store.CreateUserPool(t.Context(), &CreateUserPoolRequest{
		PoolName: "pool", UsernameAttributes: []string{attribute},
	})
	if err != nil {
		t.Fatal(err)
	}

	client, err := store.CreateUserPoolClient(t.Context(), &CreateUserPoolClientRequest{
		UserPoolID: pool.ID, ClientName: "client",
	})
	if err != nil {
		t.Fatal(err)
	}

	return store, pool.ID, client.ClientID
}

const (
	newAddress = "new@example.com"
	// secondUsername is a username in the form of no attribute.
	secondUsername = "bob"
)

// newUserWithChangedAddress signs a user up as testAddress and changes their
// email to newAddress.
func newUserWithChangedAddress(t *testing.T) (store *MemoryStorage, poolID, clientID string, user *User) {
	t.Helper()

	store, poolID, clientID = newPoolTaking(t, attrNameEmail)

	user, err := store.SignUp(t.Context(), &SignUpRequest{ClientID: clientID, Username: testAddress, Password: testPassword})
	if err != nil {
		t.Fatal(err)
	}

	err = store.ChangeUserAttributes(t.Context(), poolID, testAddress,
		[]UserAttributeInput{{Name: attrNameEmail, Value: newAddress}})
	if err != nil {
		t.Fatal(err)
	}

	return store, poolID, clientID, user
}

// The Username that is reported keeps meaning its user after the address it
// came from has changed, so nobody else can take that address until the user is
// gone.
func TestUsernameAttributes_ChangedAddress(t *testing.T) {
	t.Parallel()

	store, poolID, _, first := newUserWithChangedAddress(t)
	found := func(username string) string {
		user, err := store.AdminGetUser(t.Context(), poolID, username)
		if err != nil {
			return ""
		}

		return user.Sub
	}

	listed, _, err := store.ListUsers(t.Context(), poolID, 0, "")
	if err != nil || len(listed) != 1 {
		t.Fatalf("ListUsers = %v, %v", listed, err)
	}

	for _, username := range []string{newAddress, first.Sub, listed[0].Username} {
		if got := found(username); got != first.Sub {
			t.Errorf("after the change, %s finds %q, want %q", username, got, first.Sub)
		}
	}

	// A user without the attribute is found by the stored name.
	second, err := store.AdminCreateUser(t.Context(), &AdminCreateUserRequest{UserPoolID: poolID, Username: secondUsername})
	if err != nil {
		t.Fatal(err)
	}

	email := []UserAttributeInput{{Name: attrNameEmail, Value: testAddress}}

	var refused *ServiceError
	if err := store.ChangeUserAttributes(t.Context(), poolID, secondUsername, email); !errors.As(err, &refused) ||
		refused.Code != errAliasExists {
		t.Fatalf("taking the address another user is stored under: error = %v", err)
	}

	if err := store.AdminDeleteUser(t.Context(), poolID, testAddress); err != nil {
		t.Fatal(err)
	}

	if found(newAddress) != "" || found(secondUsername) != second.Sub {
		t.Error("deleting by the reported Username removed the wrong user")
	}

	if err := store.ChangeUserAttributes(t.Context(), poolID, secondUsername, email); err != nil {
		t.Fatalf("taking the address of a deleted user: %v", err)
	}

	if got := found(testAddress); got != second.Sub {
		t.Errorf("%s finds %q, want the second user", testAddress, got)
	}
}

// Data saved by earlier versions can hold several users with one address.
func TestUsernameAttributes_OldestOfSeveral(t *testing.T) {
	t.Parallel()

	store, poolID, _ := newPoolTaking(t, attrNameEmail)
	for username, age := range map[string]time.Duration{"newest": time.Hour, "oldest": 3 * time.Hour, "older": 2 * time.Hour} {
		store.Users[poolID][username] = &User{
			Username: username, UserPoolID: poolID, UserCreateDate: time.Unix(testNow, 0).Add(-age),
			Attributes: []UserAttribute{{Name: attrNameEmail, Value: testAddress}},
		}
	}

	user, err := store.AdminGetUser(t.Context(), poolID, testAddress)
	if err != nil || user.Username != "oldest" {
		t.Errorf("AdminGetUser(%s) = %v, %v", testAddress, user, err)
	}
}

// An address that was replaced no longer signs in, although other requests
// still take it.
func TestUsernameAttributes_SignIn(t *testing.T) {
	t.Parallel()

	store, poolID, clientID, user := newUserWithChangedAddress(t)
	signsIn := func(username string) bool {
		_, err := store.Authenticate(t.Context(), clientID, username, testPassword)

		return err == nil
	}
	setEmail := func(username, address string) {
		changes := []UserAttributeInput{{Name: attrNameEmail, Value: address}}
		if err := store.ChangeUserAttributes(t.Context(), poolID, username, changes); err != nil {
			t.Fatal(err)
		}
	}

	if err := store.ConfirmSignUp(t.Context(), clientID, testAddress, "123456"); err != nil {
		t.Fatal(err)
	}

	for username, want := range map[string]bool{newAddress: true, user.Sub: true, testAddress: false} {
		if got := signsIn(username); got != want {
			t.Errorf("after the change, sign-in as %s = %v, want %v", username, got, want)
		}
	}

	// A deleted address is replaced too, and one set back is not.
	setEmail(testAddress, "")
	afterDelete := signsIn(testAddress)

	setEmail(testAddress, testAddress)

	if afterDelete || !signsIn(testAddress) {
		t.Errorf("sign-in after deleting = %v, after setting back = %v", afterDelete, signsIn(testAddress))
	}

	_, err := store.AdminCreateUser(t.Context(), &AdminCreateUserRequest{
		UserPoolID: poolID, Username: "created@example.com", TemporaryPassword: testPassword,
		UserAttributes: []UserAttributeInput{{Name: attrNameEmail, Value: "other@example.com"}},
	})
	if err != nil {
		t.Fatal(err)
	}

	if signsIn("created@example.com") || !signsIn("other@example.com") {
		t.Error("a user created with another address signs in by the wrong one")
	}
}

// Only one user answers to a value, and the stored name of a user stays theirs.
func TestUsernameAttributes_AddressInUse(t *testing.T) {
	t.Parallel()

	store, poolID, clientID, first := newUserWithChangedAddress(t)
	email := []UserAttributeInput{{Name: attrNameEmail, Value: newAddress}}

	signUpWithSub := func(sub string) error {
		_, err := store.SignUp(t.Context(), &SignUpRequest{
			ClientID: clientID, Username: "dave@example.com", Password: testPassword,
			UserAttributes: []UserAttributeInput{{Name: attrNameSub, Value: sub}},
		})

		return err
	}
	// Signing in as the stored name would find the user with that sub first.
	subErr, storedSubErr := signUpWithSub(first.Sub), signUpWithSub(testAddress)
	_, takenErr := store.SignUp(t.Context(), &SignUpRequest{ClientID: clientID, Username: newAddress, Password: testPassword})
	_, storedErr := store.SignUp(t.Context(), &SignUpRequest{ClientID: clientID, Username: testAddress, Password: testPassword})
	_, createdErr := store.AdminCreateUser(t.Context(), &AdminCreateUserRequest{
		UserPoolID: poolID, Username: "carol", UserAttributes: email,
	})

	_, err := store.AdminCreateUser(t.Context(), &AdminCreateUserRequest{UserPoolID: poolID, Username: secondUsername})
	if err != nil {
		t.Fatal(err)
	}

	changedErr := store.ChangeUserAttributes(t.Context(), poolID, secondUsername, email)

	for operation, err := range map[string]error{
		"SignUp with a value in use": takenErr, "SignUp with a stored name": storedErr,
		"AdminCreateUser": createdErr, "a change of attributes": changedErr, "SignUp with another user's sub": subErr,
		"SignUp with another user's stored name as sub": storedSubErr,
	} {
		if err == nil {
			t.Errorf("%s succeeded", operation)
		}
	}
}

// A user signed up under a form the pool doesn't take could never be found by it.
func TestSignUp_UsernameOfAnotherForm(t *testing.T) {
	t.Parallel()

	for taken, username := range map[string]string{
		attrNameEmail:       "+15555550100",
		attrNamePhoneNumber: testAddress,
	} {
		store, _, clientID := newPoolTaking(t, taken)

		_, err := store.SignUp(t.Context(), &SignUpRequest{ClientID: clientID, Username: username, Password: testPassword})

		var serviceError *ServiceError
		if !errors.As(err, &serviceError) || serviceError.Code != errInvalidParameter {
			t.Errorf("SignUp as %s in a pool taking %s: error = %v", username, taken, err)
		}
	}
}

// email_verified says something about one address, so it must not be left next
// to another.
func TestSignUp_EmailVerifiedStaysWithItsAddress(t *testing.T) {
	t.Parallel()

	for _, email := range []string{testAddress, "other@example.com"} {
		store, _, clientID := newPoolTaking(t, attrNameEmail)
		verified := UserAttributeInput{Name: attrNameEmail + verifiedSuffix, Value: "true"}

		user, err := store.SignUp(t.Context(), &SignUpRequest{
			ClientID: clientID, Username: testAddress, Password: testPassword,
			UserAttributes: []UserAttributeInput{{Name: attrNameEmail, Value: email}, verified},
		})
		if err != nil {
			t.Fatal(err)
		}

		kept := slices.Contains(user.Attributes, UserAttribute(verified))
		sameAddress := slices.Contains(user.Attributes, UserAttribute{Name: attrNameEmail, Value: email})

		if kept != sameAddress {
			t.Errorf("SignUp with email %s gave attributes %v", email, user.Attributes)
		}
	}
}
