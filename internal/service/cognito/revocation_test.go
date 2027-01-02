package cognito

import (
	"testing"
	"time"
)

// TestRevocation_OutlastsRefreshToken checks that a sign-in stays revoked after
// its refresh token has expired, while its access token may still be good.
func TestRevocation_OutlastsRefreshToken(t *testing.T) {
	t.Parallel()

	storage := NewMemoryStorage()
	client := &UserPoolClient{ClientID: testClientName, RefreshTokenValidity: 1, TokenValidityUnits: &TokenValidityUnits{RefreshToken: "hours"}}
	user := &User{Username: testPoolName, UserPoolID: testPoolName, Sub: testPoolName}

	signedIn := time.Unix(testNow, 0)
	token := storage.grantRefreshLocked(client, user, signedIn)
	eventID := storage.RefreshTokens[token].EventID
	storage.revokeUserLocked(user)

	// A later sign-in drops the grants that nothing can come from.
	storage.grantRefreshLocked(client, user, signedIn.Add(2*time.Hour))

	if !storage.revokedLocked(eventID) {
		t.Error("the sign-in is no longer known to be revoked")
	}
}
