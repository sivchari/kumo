package cognito

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestVerifyAccessToken(t *testing.T) {
	t.Parallel()

	key, err := newSigningKey()
	if err != nil {
		t.Fatal(err)
	}

	pool := &UserPool{ID: testRegionName + "_pool", SigningKey: key}
	client := &UserPoolClient{
		ClientID: "client", IDTokenValidity: 60, AccessTokenValidity: 30,
		TokenValidityUnits: &TokenValidityUnits{AccessToken: unitMinutes, IDToken: unitMinutes},
	}
	issued := time.Unix(testNow, 0)
	issue := func(username string) (idToken, accessToken string) {
		t.Helper()

		idToken, accessToken, _, err := issueTokens(pool, client, &User{Username: username}, "http://localhost/"+pool.ID, issued)
		if err != nil {
			t.Fatal(err)
		}

		return idToken, accessToken
	}

	idToken, accessToken := issue("alice")
	// Another user's claims under the signature of this one.
	_, otherToken := issue("mallory")
	forged := otherToken[:strings.LastIndex(otherToken, ".")] + accessToken[strings.LastIndex(accessToken, "."):]

	tests := []struct {
		name  string
		token string
		now   time.Time
		want  bool
	}{
		{name: "access token", token: accessToken, now: issued, want: true},
		{name: "ID token", token: idToken, now: issued},
		{name: "expired", token: accessToken, now: issued.Add(30 * time.Minute)},
		{name: "signature of other claims", token: forged, now: issued},
	}

	pools := map[string]*UserPool{pool.ID: pool}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if _, got := verifyAccessToken(tt.token, pools, tt.now); got != tt.want {
				t.Errorf("verifyAccessToken() = %v, want %v", got, tt.want)
			}
		})
	}
}

// TestUserAttributes_ChangedWhileRead fails under the race detector when a
// change of attributes writes to a user that a response is being made from.
func TestUserAttributes_ChangedWhileRead(t *testing.T) {
	t.Parallel()

	store := NewMemoryStorage()
	svc := New(store)

	pool, err := store.CreateUserPool(t.Context(), &CreateUserPoolRequest{Region: testRegionName, PoolName: "pool"})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := store.AdminCreateUser(t.Context(), &AdminCreateUserRequest{
		UserPoolID: pool.ID, Username: secondUsername,
	}); err != nil {
		t.Fatal(err)
	}

	send := func(action, fields string) {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", strings.NewReader(
			`{"UserPoolId":"`+pool.ID+`","Username":"`+secondUsername+`"`+fields+`}`))
		req.Header.Set("X-Amz-Target", "AWSCognitoIdentityProviderService."+action)

		w := httptest.NewRecorder()
		svc.DispatchAction(w, req)

		if w.Code != http.StatusOK {
			t.Errorf("%s: status %d, %s", action, w.Code, w.Body)
		}
	}

	var wg sync.WaitGroup

	wg.Go(func() {
		for i := range 100 {
			send("AdminUpdateUserAttributes", `,"UserAttributes":[{"Name":"name","Value":"`+strconv.Itoa(i)+`"}]`)
		}
	})
	wg.Go(func() {
		for range 100 {
			send("AdminGetUser", "")
		}
	})
	wg.Wait()
}
