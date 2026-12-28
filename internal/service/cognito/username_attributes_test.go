package cognito

import (
	"errors"
	"slices"
	"testing"
)

const testAddress = "user@example.com"

// A user signed up under a form the pool doesn't take could never be found by it.
func TestSignUp_UsernameOfAnotherForm(t *testing.T) {
	t.Parallel()

	for taken, username := range map[string]string{
		attrNameEmail:       "+15555550100",
		attrNamePhoneNumber: testAddress,
	} {
		store := NewMemoryStorage()

		pool, err := store.CreateUserPool(t.Context(), &CreateUserPoolRequest{
			PoolName: "pool", UsernameAttributes: []string{taken},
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

		_, err = store.SignUp(t.Context(), &SignUpRequest{ClientID: client.ClientID, Username: username, Password: "Passw0rd!"})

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
		store := NewMemoryStorage()

		pool, err := store.CreateUserPool(t.Context(), &CreateUserPoolRequest{
			PoolName: "pool", UsernameAttributes: []string{attrNameEmail},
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

		verified := UserAttributeInput{Name: attrNameEmail + verifiedSuffix, Value: "true"}

		user, err := store.SignUp(t.Context(), &SignUpRequest{
			ClientID: client.ClientID, Username: testAddress, Password: "Passw0rd!",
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
