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
		ClientID: testClientName, IDTokenValidity: 60, AccessTokenValidity: 30,
		TokenValidityUnits: &TokenValidityUnits{AccessToken: unitMinutes, IDToken: unitMinutes},
	}
	issued := time.Unix(testNow, 0)
	issue := func(username string) (idToken, accessToken string) {
		t.Helper()

		auth := &AuthContext{Pool: pool, Client: client, User: &User{Username: username}, AuthTime: issued}

		idToken, accessToken, _, err := issueTokens(auth, "http://localhost/"+pool.ID, issued)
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

// send makes a request to the service, which must succeed, and returns the body
// of the response.
func send(t *testing.T, svc *Service, action, body string) string {
	t.Helper()

	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", strings.NewReader(body))
	req.Header.Set("X-Amz-Target", "AWSCognitoIdentityProviderService."+action)

	w := httptest.NewRecorder()
	svc.DispatchAction(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("%s %s: status %d, %s", action, body, w.Code, w.Body)
	}

	return w.Body.String()
}

// The secret of a client is not for whoever may list clients, which the SDK
// would hide by dropping what the type of a list entry lacks.
func TestListUserPoolClients_OmitsSecret(t *testing.T) {
	t.Parallel()

	store := NewMemoryStorage()

	pool, err := store.CreateUserPool(t.Context(), &CreateUserPoolRequest{Region: testRegionName, PoolName: testPoolName})
	if err != nil {
		t.Fatal(err)
	}

	client, err := store.CreateUserPoolClient(t.Context(), &CreateUserPoolClientRequest{
		UserPoolID: pool.ID, ClientName: testClientName, GenerateSecret: true,
	})
	if err != nil {
		t.Fatal(err)
	}

	body := send(t, New(store), "ListUserPoolClients", `{"UserPoolId": "`+pool.ID+`"}`)
	if !strings.Contains(body, client.ClientID) || strings.Contains(body, client.ClientSecret) {
		t.Errorf("ListUserPoolClients gave %s, want the client without its secret", body)
	}
}

// TestStoredRecords_ChangedWhileRead fails under the race detector when a change
// writes to a record that a response is being made from.
func TestStoredRecords_ChangedWhileRead(t *testing.T) {
	t.Parallel()

	const changes = 100

	store := NewMemoryStorage()
	svc := New(store)

	pool, err := store.CreateUserPool(t.Context(), &CreateUserPoolRequest{Region: testRegionName, PoolName: testPoolName})
	if err != nil {
		t.Fatal(err)
	}

	client, err := store.CreateUserPoolClient(t.Context(), &CreateUserPoolClientRequest{UserPoolID: pool.ID, ClientName: testClientName})
	if err != nil {
		t.Fatal(err)
	}

	send := func(action, body string) { send(t, svc, action, body) }
	// user returns the body of a request about the i'th user.
	user := func(i int, fields string) string {
		return `{"UserPoolId":"` + pool.ID + `","Username":"user` + strconv.Itoa(i) + `"` + fields + `}`
	}
	ofPool := `{"UserPoolId":"` + pool.ID + `"}`

	for i := range changes {
		send("SignUp", `{"ClientId":"`+client.ClientID+`","Username":"user`+strconv.Itoa(i)+`","Password":"`+testPassword+`"}`)
	}

	var wg sync.WaitGroup

	// race sends change and read at the same time, many times over.
	race := func(change func(i int), read func(i int)) {
		wg.Go(func() {
			for i := range changes {
				change(i)
			}
		})
		wg.Go(func() {
			for i := range changes {
				read(i)
			}
		})
		wg.Wait()
	}
	getFirst := func(int) { send("AdminGetUser", user(0, "")) }

	race(func(int) {
		send("AdminUpdateUserAttributes", user(0, `,"UserAttributes":[{"Name":"name","Value":"n"}]`))
	}, getFirst)
	race(func(i int) {
		send("ConfirmSignUp", `{"ClientId":"`+client.ClientID+`","Username":"user`+strconv.Itoa(i)+`","ConfirmationCode":"123456"}`)
	}, func(i int) { send("AdminGetUser", user(i, "")) })
	race(func(int) {
		send("AdminSetUserPassword", user(0, `,"Password":"`+testPassword+`","Permanent":true`))
	}, getFirst)
	race(func(int) {
		send("UpdateUserPool", `{"UserPoolId":"`+pool.ID+`","AutoVerifiedAttributes":["email"]}`)
	}, func(int) { send("DescribeUserPool", ofPool) })
}
