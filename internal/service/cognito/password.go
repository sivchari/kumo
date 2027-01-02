package cognito

import (
	"crypto/rand"
	"strings"
	"unicode/utf8"
)

const errInvalidPassword = "InvalidPasswordException"

// The lengths that Cognito keeps every password within.
const (
	shortestPassword = 6
	longestPassword  = 256
)

// minTemporaryPasswordLength is the length of a generated temporary password
// when the pool asks for no longer one.
const minTemporaryPasswordLength = 16

// The characters that a password policy can require.
const (
	upperCaseLetters = "ABCDEFGHIJKLMNOPQRSTUVWXYZ"
	lowerCaseLetters = "abcdefghijklmnopqrstuvwxyz"
	digits           = "0123456789"
	// A space counts only inside a password, and one cannot begin or end with
	// it.
	symbols = "^$*.[]{}()?-\"!@#%&/\\,><':;|_~`+= "
)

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

// defaultPasswordPolicy returns the policy of a pool that was given none.
func defaultPasswordPolicy() *PasswordPolicy {
	return &PasswordPolicy{
		MinimumLength:                 8,
		RequireUppercase:              true,
		RequireLowercase:              true,
		RequireNumbers:                true,
		RequireSymbols:                true,
		TemporaryPasswordValidityDays: 7,
	}
}

// passwordPolicy returns the policy that the pool's passwords meet.
func (p *UserPool) passwordPolicy() *PasswordPolicy {
	if p == nil || p.Policies == nil || p.Policies.PasswordPolicy == nil {
		return defaultPasswordPolicy()
	}

	return p.Policies.PasswordPolicy
}

// checkPassword refuses a password that the pool's policy does not take. It is
// for passwords being set: one that an earlier version took still signs in.
func (p *UserPool) checkPassword(password string) error {
	policy := p.passwordPolicy()
	length := utf8.RuneCountInString(password)
	lacks := func(required bool, characters string) bool {
		return required && !strings.ContainsAny(password, characters)
	}

	var problem string

	switch {
	case length < max(int(policy.MinimumLength), shortestPassword):
		problem = "Password not long enough"
	case length > longestPassword:
		problem = "Password too long"
	case strings.TrimSpace(password) != password:
		problem = "Password must not begin or end with a space"
	case lacks(policy.RequireUppercase, upperCaseLetters):
		problem = "Password must have uppercase characters"
	case lacks(policy.RequireLowercase, lowerCaseLetters):
		problem = "Password must have lowercase characters"
	case lacks(policy.RequireNumbers, digits):
		problem = "Password must have numeric characters"
	case lacks(policy.RequireSymbols, symbols):
		problem = "Password must have symbol characters"
	default:
		return nil
	}

	return &ServiceError{Code: errInvalidPassword, Message: "Password did not conform with policy: " + problem}
}
