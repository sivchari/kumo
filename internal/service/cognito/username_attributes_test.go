package cognito

import (
	"slices"
	"testing"
)

// email_verified says something about one address, so it must not be left next
// to another.
func TestSignUp_EmailVerifiedStaysWithItsAddress(t *testing.T) {
	t.Parallel()

	for _, email := range []string{"user@example.com", "other@example.com"} {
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
			ClientID: client.ClientID, Username: "user@example.com", Password: "Passw0rd!",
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
