package service

import (
	"fmt"
	"os"
	"sync"
)

const (
	// DefaultAccountID is the AWS account ID the emulator reports when
	// AccountIDEnv is not set.
	DefaultAccountID = "000000000000"

	// AccountIDEnv is the environment variable that overrides the account ID.
	AccountIDEnv = "KUMO_ACCOUNT_ID"

	accountIDLength = 12
)

// accountID resolves the configured account ID once, because services embed it
// into the ARNs they build and a value that changed mid-run would split the
// emulator across two accounts.
var accountID = sync.OnceValues(resolveAccountID)

// resolveAccountID reads and validates KUMO_ACCOUNT_ID on every call; accountID
// caches its result.
func resolveAccountID() (string, error) {
	return parseAccountID(os.Getenv(AccountIDEnv))
}

// AccountID returns the AWS account ID shared by every service.
//
// It returns the value of KUMO_ACCOUNT_ID when set and DefaultAccountID
// otherwise. An invalid KUMO_ACCOUNT_ID is returned unchanged rather than
// replaced by the default, so the misconfiguration stays visible; the server
// must call ValidateAccountID before it serves requests and refuse to start on
// error.
func AccountID() string {
	id, err := accountID()
	if err != nil {
		return os.Getenv(AccountIDEnv)
	}

	return id
}

// ValidateAccountID reports whether KUMO_ACCOUNT_ID, when set, is a valid AWS
// account ID.
func ValidateAccountID() error {
	_, err := accountID()

	return err
}

// parseAccountID returns DefaultAccountID for an empty value and otherwise
// requires exactly 12 ASCII digits.
func parseAccountID(v string) (string, error) {
	if v == "" {
		return DefaultAccountID, nil
	}

	if len(v) != accountIDLength {
		return "", fmt.Errorf("invalid %s %q: must be exactly %d digits", AccountIDEnv, v, accountIDLength)
	}

	for i := range len(v) {
		if v[i] < '0' || v[i] > '9' {
			return "", fmt.Errorf("invalid %s %q: must contain only ASCII digits", AccountIDEnv, v)
		}
	}

	return v, nil
}
