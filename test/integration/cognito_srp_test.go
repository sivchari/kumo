//go:build integration

package integration

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"math/big"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cognitoidentityprovider"
	"github.com/aws/aws-sdk-go-v2/service/cognitoidentityprovider/types"
)

// This file is a user's side of USER_SRP_AUTH as Amplify computes it, written
// apart from the server's.

// srpGroupPrime is the 3072-bit prime of RFC 5054. Cognito takes the generator
// 2 with it.
const srpGroupPrime = "" +
	"FFFFFFFF FFFFFFFF C90FDAA2 2168C234 C4C6628B 80DC1CD1 29024E08 8A67CC74" +
	"020BBEA6 3B139B22 514A0879 8E3404DD EF9519B3 CD3A431B 302B0A6D F25F1437" +
	"4FE1356D 6D51C245 E485B576 625E7EC6 F44C42E9 A637ED6B 0BFF5CB6 F406B7ED" +
	"EE386BFB 5A899FA5 AE9F2411 7C4B1FE6 49286651 ECE45B3D C2007CB8 A163BF05" +
	"98DA4836 1C55D39A 69163FA8 FD24CF5F 83655D23 DCA3AD96 1C62F356 208552BB" +
	"9ED52907 7096966D 670C354E 4ABC9804 F1746C08 CA18217C 32905E46 2E36CE3B" +
	"E39E772C 180E8603 9B2783A2 EC07A28F B5C55DF0 6F4C52C9 DE2BCBF6 95581718" +
	"3995497C EA956AE5 15D22618 98FA0510 15728E5A 8AAAC42D AD33170D 04507A33" +
	"A85521AB DF1CBA64 ECFB8504 58DBEF0A 8AEA7157 5D060C7D B3970F85 A6E1E4C7" +
	"ABF5AE8C DB0933D7 1E8C94E0 4A25619D CEE3D226 1AD2EE6B F12FFA06 D98A0864" +
	"D8760273 3EC86A64 521F2B18 177B200C BBE11757 7A615D6C 770988C0 BAD946E2" +
	"08E24FA0 74E5AB31 43DB5BFC E0FD108E 4B82D120 A93AD2CA FFFFFFFF FFFFFFFF"

// srpSession is the values that a client keeps between its two requests.
type srpSession struct {
	n, g, private, public *big.Int
}

func newSRPSession(t *testing.T) srpSession {
	t.Helper()

	n, ok := new(big.Int).SetString(strings.ReplaceAll(srpGroupPrime, " ", ""), 16)
	if !ok || n.BitLen() != 3072 {
		t.Fatalf("the group prime has %d bits", n.BitLen())
	}

	private, err := rand.Int(rand.Reader, n)
	if err != nil {
		t.Fatal(err)
	}

	g := big.NewInt(2)

	return srpSession{n: n, g: g, private: private, public: new(big.Int).Exp(g, private, n)}
}

// parameters returns the parameters that start signing in.
func (s srpSession) parameters(username string) map[string]string {
	return map[string]string{"USERNAME": username, "SRP_A": s.public.Text(16)}
}

// answer returns the responses to the PASSWORD_VERIFIER challenge for a user
// with the password.
func (s srpSession) answer(t *testing.T, poolID, password string, challenge map[string]string) map[string]string {
	t.Helper()

	// padded is the padHex of Amplify: an even number of digits whose first is
	// below 8, as bytes.
	padded := func(n *big.Int) []byte {
		return n.FillBytes(make([]byte, n.BitLen()/8+1))
	}
	sum := func(parts ...[]byte) []byte {
		h := sha256.New()
		for _, part := range parts {
			h.Write(part)
		}

		return h.Sum(nil)
	}
	number := func(b []byte) *big.Int { return new(big.Int).SetBytes(b) }
	mac := func(key []byte, parts ...[]byte) []byte {
		h := hmac.New(sha256.New, key)
		for _, part := range parts {
			h.Write(part)
		}

		return h.Sum(nil)
	}
	fromHex := func(name string) *big.Int {
		value, ok := new(big.Int).SetString(challenge[name], 16)
		if !ok {
			t.Fatalf("challenge parameter %s = %q", name, challenge[name])
		}

		return value
	}

	_, poolName, _ := strings.Cut(poolID, "_")
	username := challenge["USER_ID_FOR_SRP"]
	salt, serverPublic := fromHex("SALT"), fromHex("SRP_B")

	block, err := base64.StdEncoding.DecodeString(challenge["SECRET_BLOCK"])
	if err != nil {
		t.Fatal(err)
	}

	k := number(sum(padded(s.n), padded(s.g)))
	u := number(sum(padded(s.public), padded(serverPublic)))
	x := number(sum(padded(salt), sum([]byte(poolName+username+":"+password))))

	// S = (B - k * g^x) ^ (a + u * x) mod N
	base := new(big.Int).Exp(s.g, x, s.n)
	base.Sub(serverPublic, base.Mul(base, k)).Mod(base, s.n)
	secret := new(big.Int).Exp(base, new(big.Int).Add(s.private, new(big.Int).Mul(u, x)), s.n)

	key := mac(mac(padded(u), padded(secret)), []byte("Caldera Derived Key"), []byte{1})[:16]
	timestamp := time.Now().UTC().Format("Mon Jan 2 15:04:05 UTC 2006")
	signature := mac(key, []byte(poolName), []byte(username), block, []byte(timestamp))

	return map[string]string{
		"USERNAME":                    username,
		"PASSWORD_CLAIM_SECRET_BLOCK": challenge["SECRET_BLOCK"],
		"PASSWORD_CLAIM_SIGNATURE":    base64.StdEncoding.EncodeToString(signature),
		"TIMESTAMP":                   timestamp,
	}
}

// A user with a temporary password signs in only to choose their own, whichever
// way they show that they know it.
func TestCognito_NewPasswordRequired(t *testing.T) {
	client := newCognitoClient(t)
	ctx := t.Context()
	poolID := createCognitoPool(t, client, &cognitoidentityprovider.CreateUserPoolInput{})
	clientID := createCognitoClientID(t, client, poolID)

	const temporary, chosen = "Temp0rary!", "Ch0sen!word"

	for _, username := range []string{"alice", "bob", "carol"} {
		if _, err := client.AdminCreateUser(ctx, &cognitoidentityprovider.AdminCreateUserInput{
			UserPoolId: aws.String(poolID), Username: aws.String(username), TemporaryPassword: aws.String(temporary),
			UserAttributes: userAttributes("email", username+"@example.com"),
		}); err != nil {
			t.Fatal(err)
		}
	}

	challenged := func(name types.ChallengeNameType, result *types.AuthenticationResultType, parameters map[string]string, username string) {
		t.Helper()

		if name != types.ChallengeNameTypeNewPasswordRequired || result != nil ||
			parameters["USER_ID_FOR_SRP"] != username || !strings.Contains(parameters["userAttributes"], username+"@example.com") {
			t.Fatalf("challenge = %q with result %+v and parameters %v", name, result, parameters)
		}
	}
	signedIn := func(result *types.AuthenticationResultType, username string) {
		t.Helper()

		if result == nil || tokenClaims(t, result.AccessToken)["username"] != username {
			t.Errorf("result = %+v, want the tokens of %s", result, username)
		}
	}

	out, err := signInCognitoUser(ctx, client, clientID, "alice", temporary)
	if err != nil {
		t.Fatal(err)
	}

	challenged(out.ChallengeName, out.AuthenticationResult, out.ChallengeParameters, "alice")

	respond := func(responses map[string]string) (*cognitoidentityprovider.RespondToAuthChallengeOutput, error) {
		return client.RespondToAuthChallenge(ctx, &cognitoidentityprovider.RespondToAuthChallengeInput{
			ClientId: aws.String(clientID), ChallengeName: out.ChallengeName, Session: out.Session,
			ChallengeResponses: responses,
		})
	}

	// An answer that is not taken leaves the session.
	_, err = respond(map[string]string{"USERNAME": "alice"})
	assertAPIErrorCode(t, err, "InvalidParameterException")

	responses := map[string]string{"USERNAME": "alice", "NEW_PASSWORD": chosen, "userAttributes.name": "Alice"}

	answered, err := respond(responses)
	if err != nil {
		t.Fatal(err)
	}

	signedIn(answered.AuthenticationResult, "alice")

	_, err = respond(responses)
	assertAPIErrorCode(t, err, "NotAuthorizedException")

	user, err := client.AdminGetUser(ctx, &cognitoidentityprovider.AdminGetUserInput{
		UserPoolId: aws.String(poolID), Username: aws.String("alice"),
	})
	if err != nil {
		t.Fatal(err)
	}

	if name := attributeMap(user.UserAttributes)["name"]; user.UserStatus != types.UserStatusTypeConfirmed || name != "Alice" {
		t.Errorf("status = %q and name = %q, want CONFIRMED and Alice", user.UserStatus, name)
	}

	_, err = signInCognitoUser(ctx, client, clientID, "alice", temporary)
	assertAPIErrorCode(t, err, "NotAuthorizedException")

	again, err := signInCognitoUser(ctx, client, clientID, "alice", chosen)
	if err != nil {
		t.Fatal(err)
	}

	signedIn(again.AuthenticationResult, "alice")

	admin, err := client.AdminInitiateAuth(ctx, &cognitoidentityprovider.AdminInitiateAuthInput{
		UserPoolId: aws.String(poolID), ClientId: aws.String(clientID), AuthFlow: types.AuthFlowTypeAdminUserPasswordAuth,
		AuthParameters: map[string]string{"USERNAME": "bob", "PASSWORD": temporary},
	})
	if err != nil {
		t.Fatal(err)
	}

	challenged(admin.ChallengeName, admin.AuthenticationResult, admin.ChallengeParameters, "bob")

	adminAnswered, err := client.AdminRespondToAuthChallenge(ctx, &cognitoidentityprovider.AdminRespondToAuthChallengeInput{
		UserPoolId: aws.String(poolID), ClientId: aws.String(clientID), ChallengeName: admin.ChallengeName,
		Session:            admin.Session,
		ChallengeResponses: map[string]string{"USERNAME": "bob", "NEW_PASSWORD": chosen},
	})
	if err != nil {
		t.Fatal(err)
	}

	signedIn(adminAnswered.AuthenticationResult, "bob")

	session := newSRPSession(t)

	started, err := client.InitiateAuth(ctx, &cognitoidentityprovider.InitiateAuthInput{
		ClientId: aws.String(clientID), AuthFlow: types.AuthFlowTypeUserSrpAuth,
		AuthParameters: session.parameters("carol"),
	})
	if err != nil {
		t.Fatal(err)
	}

	verified, err := client.RespondToAuthChallenge(ctx, &cognitoidentityprovider.RespondToAuthChallengeInput{
		ClientId: aws.String(clientID), ChallengeName: started.ChallengeName,
		ChallengeResponses: session.answer(t, poolID, temporary, started.ChallengeParameters),
	})
	if err != nil {
		t.Fatal(err)
	}

	challenged(verified.ChallengeName, verified.AuthenticationResult, verified.ChallengeParameters, "carol")
}

func TestCognito_SRP(t *testing.T) {
	client := newCognitoClient(t)
	ctx := t.Context()
	poolID := createCognitoPool(t, client, &cognitoidentityprovider.CreateUserPoolInput{})
	clientID := createCognitoClientID(t, client, poolID)
	createCognitoUser(t, client, poolID, "alice")
	confirmCognitoUser(t, client, poolID, "alice")

	session := newSRPSession(t)
	start := func() map[string]string {
		t.Helper()

		out, err := client.InitiateAuth(ctx, &cognitoidentityprovider.InitiateAuthInput{
			ClientId: aws.String(clientID), AuthFlow: types.AuthFlowTypeUserSrpAuth,
			AuthParameters: session.parameters("alice"),
		})
		if err != nil {
			t.Fatal(err)
		}

		if out.ChallengeName != types.ChallengeNameTypePasswordVerifier || out.AuthenticationResult != nil {
			t.Fatalf("challenge = %q with result %+v", out.ChallengeName, out.AuthenticationResult)
		}

		return out.ChallengeParameters
	}
	respond := func(responses map[string]string) (*cognitoidentityprovider.RespondToAuthChallengeOutput, error) {
		return client.RespondToAuthChallenge(ctx, &cognitoidentityprovider.RespondToAuthChallengeInput{
			ClientId: aws.String(clientID), ChallengeName: types.ChallengeNameTypePasswordVerifier,
			ChallengeResponses: responses,
		})
	}
	checkSignedIn := func(result *types.AuthenticationResultType) {
		t.Helper()

		if result == nil || result.RefreshToken == nil || tokenClaims(t, result.AccessToken)["username"] != "alice" {
			t.Errorf("result = %+v, want the tokens of alice", result)
		}
	}

	right := session.answer(t, poolID, cognitoPassword, start())

	out, err := respond(right)
	if err != nil {
		t.Fatal(err)
	}

	checkSignedIn(out.AuthenticationResult)

	// An answer is good once.
	_, err = respond(right)
	assertAPIErrorCode(t, err, "NotAuthorizedException")

	_, err = respond(session.answer(t, poolID, "Wr0ng!password", start()))
	assertAPIErrorCode(t, err, "NotAuthorizedException")

	challenge, err := client.AdminInitiateAuth(ctx, &cognitoidentityprovider.AdminInitiateAuthInput{
		UserPoolId: aws.String(poolID), ClientId: aws.String(clientID), AuthFlow: types.AuthFlowTypeUserSrpAuth,
		AuthParameters: session.parameters("alice"),
	})
	if err != nil {
		t.Fatal(err)
	}

	answered, err := client.AdminRespondToAuthChallenge(ctx, &cognitoidentityprovider.AdminRespondToAuthChallengeInput{
		UserPoolId: aws.String(poolID), ClientId: aws.String(clientID), ChallengeName: challenge.ChallengeName,
		ChallengeResponses: session.answer(t, poolID, cognitoPassword, challenge.ChallengeParameters),
	})
	if err != nil {
		t.Fatal(err)
	}

	checkSignedIn(answered.AuthenticationResult)
}
