package secretsmanager

import (
	"testing"
	"unicode"
)

// A character required of one type must not sit at a fixed place.
func TestGenerateRandomPassword_RequiredTypesAreShuffled(t *testing.T) {
	t.Parallel()

	length := int64(4)

	// Each password starts with an upper-case letter once in four, so one of
	// this many does not unless the order is fixed.
	for range 200 {
		password, err := generateRandomPassword(&GetRandomPasswordRequest{PasswordLength: &length})
		if err != nil {
			t.Fatal(err)
		}

		if !unicode.IsUpper(rune(password[0])) {
			return
		}
	}

	t.Error("every password starts with an upper-case letter")
}
