// Package cognito provides AWS Cognito Identity Provider service emulation.
package cognito

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"maps"
	"math/big"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/google/uuid"
)

// JWT/JWKS constants.
const (
	signingAlg     = "RS256"
	idTokenUse     = "id"
	accessTokenUse = "access"
	accessScope    = "aws.cognito.signin.user.admin"
	// rsaKeyBits is the modulus size for User Pool signing keys.
	rsaKeyBits = 2048
)

// signingKey is a User Pool's RSA key pair plus its key id (kid). It is stored
// on UserPool and persisted as PKCS#8 DER so the published JWKS stays stable
// across restarts when KUMO_DATA_DIR is set. signingKeyJSON (its on-disk form)
// lives in types.go alongside the other wire/persistence structs.
type signingKey struct {
	KeyID      string
	PrivateKey *rsa.PrivateKey
}

// newSigningKey generates a fresh RSA key pair and key id.
func newSigningKey() (*signingKey, error) {
	priv, err := rsa.GenerateKey(rand.Reader, rsaKeyBits)
	if err != nil {
		return nil, fmt.Errorf("generate signing key: %w", err)
	}

	return &signingKey{KeyID: uuid.New().String(), PrivateKey: priv}, nil
}

// MarshalJSON serializes the key id and the PKCS#8 DER of the private key.
func (k *signingKey) MarshalJSON() ([]byte, error) {
	der, err := x509.MarshalPKCS8PrivateKey(k.PrivateKey)
	if err != nil {
		return nil, fmt.Errorf("marshal signing key: %w", err)
	}

	data, err := json.Marshal(signingKeyJSON{KeyID: k.KeyID, DER: der})
	if err != nil {
		return nil, fmt.Errorf("marshal signing key json: %w", err)
	}

	return data, nil
}

// UnmarshalJSON restores the key id and parses the PKCS#8 DER private key.
func (k *signingKey) UnmarshalJSON(data []byte) error {
	var aux signingKeyJSON

	if err := json.Unmarshal(data, &aux); err != nil {
		return fmt.Errorf("unmarshal signing key json: %w", err)
	}

	parsed, err := x509.ParsePKCS8PrivateKey(aux.DER)
	if err != nil {
		return fmt.Errorf("parse signing key: %w", err)
	}

	rsaKey, ok := parsed.(*rsa.PrivateKey)
	if !ok {
		return fmt.Errorf("signing key is not RSA: %T", parsed)
	}

	k.KeyID = aux.KeyID
	k.PrivateKey = rsaKey

	return nil
}

// signRS256 builds an RS256 JWS compact serialization (RSASSA-PKCS1-v1_5 +
// SHA-256) from the already-marshalled header and claims.
func signRS256(headerJSON, claimsJSON []byte, key *rsa.PrivateKey) (string, error) {
	enc := base64.RawURLEncoding
	signingInput := enc.EncodeToString(headerJSON) + "." + enc.EncodeToString(claimsJSON)

	sum := sha256.Sum256([]byte(signingInput))

	sig, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, sum[:])
	if err != nil {
		return "", fmt.Errorf("sign jwt: %w", err)
	}

	return signingInput + "." + enc.EncodeToString(sig), nil
}

// attributeClaims returns the claims of the ID token that the attributes of a
// user give: one for each, of which the "_verified" ones are booleans.
func attributeClaims(attributes []UserAttribute) map[string]any {
	claims := map[string]any{}

	for _, attribute := range attributes {
		switch {
		case attribute.Value == "":
		case strings.HasSuffix(attribute.Name, verifiedSuffix):
			claims[attribute.Name] = attribute.Value == "true"
		default:
			claims[attribute.Name] = attribute.Value
		}
	}

	return claims
}

// sessionClaims returns the claims that the ID and access tokens of a sign-in
// share: whose and when they are, the sign-in that they name by event_id, and
// origin_jti when the client's tokens can be revoked.
func sessionClaims(auth *AuthContext, issuer string, now time.Time) map[string]any {
	claims := map[string]any{
		attrNameSub: auth.User.Sub,
		"iss":       issuer,
		"auth_time": auth.AuthTime.Unix(),
		"iat":       now.Unix(),
	}

	if auth.EventID == "" {
		return claims
	}

	claims["event_id"] = auth.EventID
	if auth.Client.revokesTokens() {
		claims["origin_jti"] = auth.EventID
	}

	return claims
}

// issueTokens builds and signs the RS256 ID and access tokens for a successful
// authentication. expiresIn is the access token lifetime in seconds.
func issueTokens(auth *AuthContext, issuer string, now time.Time) (idToken, accessToken string, expiresIn int32, err error) {
	pool, client, user := auth.Pool, auth.Client, auth.User

	header, err := json.Marshal(map[string]string{"kid": pool.SigningKey.KeyID, "alg": signingAlg})
	if err != nil {
		return "", "", 0, fmt.Errorf("marshal jwt header: %w", err)
	}

	idGroups, accessGroups := groupClaims(auth.Groups)

	claims := attributeClaims(user.Attributes)
	// These are set after the attributes, which cannot replace them.
	maps.Copy(claims, sessionClaims(auth, issuer, now))
	maps.Copy(claims, idGroups)
	maps.Copy(claims, map[string]any{
		"aud":              client.ClientID,
		"token_use":        idTokenUse,
		"cognito:username": user.Username,
		"exp":              now.Add(client.idTokenLifetime()).Unix(),
		"jti":              uuid.New().String(),
	})

	idClaims, err := json.Marshal(claims)
	if err != nil {
		return "", "", 0, fmt.Errorf("marshal id claims: %w", err)
	}

	access := sessionClaims(auth, issuer, now)
	maps.Copy(access, accessGroups)
	maps.Copy(access, map[string]any{
		"token_use": accessTokenUse,
		"client_id": client.ClientID,
		"username":  user.Username,
		"scope":     accessScope,
		"exp":       now.Add(client.accessTokenLifetime()).Unix(),
		"jti":       uuid.New().String(),
	})

	accessClaims, err := json.Marshal(access)
	if err != nil {
		return "", "", 0, fmt.Errorf("marshal access claims: %w", err)
	}

	idToken, err = signRS256(header, idClaims, pool.SigningKey.PrivateKey)
	if err != nil {
		return "", "", 0, err
	}

	accessToken, err = signRS256(header, accessClaims, pool.SigningKey.PrivateKey)
	if err != nil {
		return "", "", 0, err
	}

	return idToken, accessToken, int32(client.accessTokenLifetime().Seconds()), nil
}

// userPoolID returns the ID of the pool that issued the token, which ends the
// issuer that buildIssuer makes.
func (c *accessTokenClaims) userPoolID() string {
	return path.Base(c.Issuer)
}

// verifyAccessToken returns the claims of token and whether it is an access
// token, not expired at now, signed with the key of the pool that it names.
func verifyAccessToken(token string, pools map[string]*UserPool, now time.Time) (accessTokenClaims, bool) {
	var claims accessTokenClaims

	signed, signature, _ := cutLast(token, ".")
	_, payload, _ := strings.Cut(signed, ".")

	claimsJSON, err := base64.RawURLEncoding.DecodeString(payload)
	if err != nil || json.Unmarshal(claimsJSON, &claims) != nil {
		return claims, false
	}

	pool := pools[claims.userPoolID()]
	if pool == nil || pool.SigningKey == nil || claims.TokenUse != accessTokenUse || now.Unix() >= claims.Expires {
		return claims, false
	}

	sig, err := base64.RawURLEncoding.DecodeString(signature)
	sum := sha256.Sum256([]byte(signed))

	return claims, err == nil &&
		rsa.VerifyPKCS1v15(&pool.SigningKey.PrivateKey.PublicKey, crypto.SHA256, sum[:], sig) == nil
}

// cutLast is strings.Cut around the last sep in s.
func cutLast(s, sep string) (before, after string, found bool) {
	i := strings.LastIndex(s, sep)
	if i < 0 {
		return s, "", false
	}

	return s[:i], s[i+len(sep):], true
}

// buildJWKS derives the JWK Set for a public key and its key id. n is the
// modulus as big-endian bytes, e is the public exponent as its minimal
// big-endian bytes, both base64url-encoded.
func buildJWKS(pub *rsa.PublicKey, kid string) jwkSet {
	return jwkSet{
		Keys: []jwk{
			{
				Kty: "RSA",
				Use: "sig",
				Alg: signingAlg,
				Kid: kid,
				N:   base64.RawURLEncoding.EncodeToString(pub.N.Bytes()),
				E:   base64.RawURLEncoding.EncodeToString(big.NewInt(int64(pub.E)).Bytes()),
			},
		},
	}
}

// buildIssuer derives the token issuer from the request host so it matches the
// host the Authorizer uses to fetch JWKS: iss = http://{host}/{userPoolID}.
func buildIssuer(r *http.Request, poolID string) string {
	return "http://" + r.Host + "/" + poolID
}
