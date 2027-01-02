package cognito

import "crypto/rand"

// minTemporaryPasswordLength is the length of a generated temporary password
// when the pool asks for no longer one.
const minTemporaryPasswordLength = 16

// temporaryPassword returns a random password of at least minLength characters
// that has every character class a password policy can require.
func temporaryPassword(minLength int) string {
	// rand.Text gives upper-case letters and digits.
	password := "a1!" + rand.Text()
	for len(password) < max(minLength, minTemporaryPasswordLength) {
		password += rand.Text()
	}

	return password
}

// minPasswordLength returns the minimum length that the pool's password policy
// asks for, or 0 when it says nothing.
func (p *UserPool) minPasswordLength() int {
	if p.Policies == nil || p.Policies.PasswordPolicy == nil {
		return 0
	}

	return int(p.Policies.PasswordPolicy.MinimumLength)
}
