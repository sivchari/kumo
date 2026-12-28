package cognito

import (
	"slices"
	"strings"
	"testing"
	"time"
)

func TestChangedAttributes(t *testing.T) {
	t.Parallel()

	const (
		verified   = attrNameEmail + verifiedSuffix
		yes        = "true"
		newAddress = "new@example.com"
	)

	current := []UserAttribute{{Name: attrNameEmail, Value: testEmail}, {Name: verified, Value: yes}}

	tests := []struct {
		name    string
		changes []UserAttributeInput
		want    []UserAttribute
	}{
		{
			name:    "the same address stays verified",
			changes: []UserAttributeInput{{Name: attrNameEmail, Value: testEmail}},
			want:    current,
		},
		{
			name:    "a new address is not verified",
			changes: []UserAttributeInput{{Name: attrNameEmail, Value: newAddress}},
			want:    []UserAttribute{{Name: attrNameEmail, Value: newAddress}, {Name: verified, Value: unverified}},
		},
		{
			name:    "a new address said to be verified",
			changes: []UserAttributeInput{{Name: attrNameEmail, Value: newAddress}, {Name: verified, Value: yes}},
			want:    []UserAttribute{{Name: attrNameEmail, Value: newAddress}, {Name: verified, Value: yes}},
		},
		{
			name:    "a deleted address",
			changes: []UserAttributeInput{{Name: attrNameEmail}, {Name: verified, Value: yes}},
			want:    []UserAttribute{},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := changedAttributes(current, tt.changes); !slices.Equal(got, tt.want) {
				t.Errorf("changedAttributes(%v) = %v, want %v", tt.changes, got, tt.want)
			}
		})
	}
}

func TestVerifyAccessToken(t *testing.T) {
	t.Parallel()

	pool, client, user := newAuthFixtures(t)
	issued := time.Unix(testNow, 0)

	idToken, accessToken, expiresIn, err := issueTokens(pool, client, user, testIssuer, issued)
	if err != nil {
		t.Fatal(err)
	}

	// Another user's claims under the signature of this one.
	forged := *user
	forged.Username = "mallory"

	_, otherToken, _, err := issueTokens(pool, client, &forged, testIssuer, issued)
	if err != nil {
		t.Fatal(err)
	}

	forgedToken := otherToken[:strings.LastIndex(otherToken, ".")] + accessToken[strings.LastIndex(accessToken, "."):]
	expired := issued.Add(time.Duration(expiresIn) * time.Second)

	tests := []struct {
		name  string
		token string
		now   time.Time
		want  bool
	}{
		{name: "access token", token: accessToken, now: issued, want: true},
		{name: "ID token", token: idToken, now: issued},
		{name: "expired", token: accessToken, now: expired},
		{name: "signature of other claims", token: forgedToken, now: issued},
		{name: "not a token", token: "token", now: issued},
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
