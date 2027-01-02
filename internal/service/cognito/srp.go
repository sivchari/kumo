package cognito

import (
	"context"
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"math/big"
	"strings"
	"time"
)

// srpPrime is the 3072-bit prime of RFC 3526, which RFC 5054 lists too. Cognito
// uses it with the generator 2.
const srpPrime = "FFFFFFFFFFFFFFFFC90FDAA22168C234C4C6628B80DC1CD129024E088A67CC74" +
	"020BBEA63B139B22514A08798E3404DDEF9519B3CD3A431B302B0A6DF25F1437" +
	"4FE1356D6D51C245E485B576625E7EC6F44C42E9A637ED6B0BFF5CB6F406B7ED" +
	"EE386BFB5A899FA5AE9F24117C4B1FE649286651ECE45B3DC2007CB8A163BF05" +
	"98DA48361C55D39A69163FA8FD24CF5F83655D23DCA3AD961C62F356208552BB" +
	"9ED529077096966D670C354E4ABC9804F1746C08CA18217C32905E462E36CE3B" +
	"E39E772C180E86039B2783A2EC07A28FB5C55DF06F4C52C9DE2BCBF695581718" +
	"3995497CEA956AE515D2261898FA051015728E5A8AAAC42DAD33170D04507A33" +
	"A85521ABDF1CBA64ECFB850458DBEF0A8AEA71575D060C7DB3970F85A6E1E4C7" +
	"ABF5AE8CDB0933D71E8C94E04A25619DCEE3D2261AD2EE6BF12FFA06D98A0864" +
	"D87602733EC86A64521F2B18177B200CBBE117577A615D6C770988C0BAD946E2" +
	"08E24FA074E5AB3143DB5BFCE0FD108E4B82D120A93AD2CAFFFFFFFFFFFFFFFF"

const (
	srpGenerator  = 2
	srpKeyInfo    = "Caldera Derived Key"
	srpKeyLength  = 16
	srpSaltLength = 16
	srpBlockSize  = 64
)

// The parameters of the PASSWORD_VERIFIER challenge and of the answer to it.
const (
	paramSRPA           = "SRP_A"
	paramSRPB           = "SRP_B"
	paramSalt           = "SALT"
	paramSRPBlock       = "SECRET_BLOCK"
	paramUserIDForSRP   = "USER_ID_FOR_SRP"
	paramClaimBlock     = "PASSWORD_CLAIM_SECRET_BLOCK"
	paramClaimSignature = "PASSWORD_CLAIM_SIGNATURE"
	paramTimestamp      = "TIMESTAMP"
)

// srpExchange is the server's side of one sign-in with SRP.
type srpExchange struct {
	salt   *big.Int
	public *big.Int
	// key is what the client can derive too if it knows the password.
	key []byte
}

// newSRPExchange answers the public value of a client, for the user whom
// identity names: the pool name followed by the username. It is SRP-6a with
// SHA-256, as Amplify computes it.
func newSRPExchange(identity, password, clientValue string) (*srpExchange, error) {
	n, _ := new(big.Int).SetString(srpPrime, 16)
	g := big.NewInt(srpGenerator)

	clientPublic, ok := new(big.Int).SetString(clientValue, 16)
	if !ok || clientPublic.Sign() <= 0 || new(big.Int).Mod(clientPublic, n).Sign() == 0 {
		return nil, invalidParameter("Invalid SRP_A")
	}

	salt, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 8*srpSaltLength))
	if err != nil {
		return nil, fmt.Errorf("generate salt: %w", err)
	}

	private, err := rand.Int(rand.Reader, n)
	if err != nil {
		return nil, fmt.Errorf("generate SRP private value: %w", err)
	}

	inner := sha256.Sum256([]byte(identity + ":" + password))
	verifier := new(big.Int).Exp(g, srpHash(padded(salt), inner[:]), n)

	public := new(big.Int).Mul(srpHash(padded(n), padded(g)), verifier)
	public.Add(public, new(big.Int).Exp(g, private, n)).Mod(public, n)

	scramble := srpHash(padded(clientPublic), padded(public))
	secret := new(big.Int).Exp(verifier, scramble, n)
	secret.Mul(secret, clientPublic).Exp(secret, private, n)

	key, err := hkdf.Key(sha256.New, padded(secret), padded(scramble), srpKeyInfo, srpKeyLength)
	if err != nil {
		return nil, fmt.Errorf("derive SRP key: %w", err)
	}

	return &srpExchange{salt: salt, public: public, key: key}, nil
}

// padded returns the bytes of n that SRP hashes, which have a zero byte ahead
// when the first has its high bit set.
func padded(n *big.Int) []byte {
	b := n.Bytes()
	if len(b) == 0 || b[0]&0x80 != 0 {
		return append([]byte{0}, b...)
	}

	return b
}

// srpHash returns the SHA-256 hash of the parts as a number.
func srpHash(parts ...[]byte) *big.Int {
	hash := sha256.New()
	for _, part := range parts {
		hash.Write(part)
	}

	return new(big.Int).SetBytes(hash.Sum(nil))
}

// poolName returns the part of a pool ID that follows the region.
func poolName(poolID string) string {
	_, name, _ := strings.Cut(poolID, "_")

	return name
}

// StartSRP challenges the user to show that they know their password without
// sending it.
func (s *MemoryStorage) StartSRP(_ context.Context, clientID, username, clientValue string) (*AuthContext, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	client, pool, user, err := s.signingInLocked(clientID, username)
	if err != nil {
		return nil, err
	}

	if err := user.checkPasswordSet(); err != nil {
		return nil, err
	}

	// Earlier versions saved users without a password, whom none signs in as.
	if user.Password == "" {
		return nil, &ServiceError{Code: errNotAuthorized, Message: msgWrongPassword}
	}

	exchange, err := newSRPExchange(poolName(pool.ID)+user.Username, user.Password, clientValue)
	if err != nil {
		return nil, err
	}

	block := make([]byte, srpBlockSize)
	if _, err := rand.Read(block); err != nil {
		return nil, fmt.Errorf("generate secret block: %w", err)
	}

	encoded := base64.StdEncoding.EncodeToString(block)
	s.holdChallengeLocked(encoded, &pendingChallenge{
		name: ChallengePasswordVerifier, clientID: clientID, username: user.Username, sub: user.Sub,
		expires: time.Now().Add(challengeLifetime), key: exchange.key,
	})

	return &AuthContext{User: user, Pool: pool, Client: client, Challenge: &Challenge{
		Name: ChallengePasswordVerifier,
		Parameters: map[string]string{
			paramSalt:         exchange.salt.Text(16),
			paramSRPB:         exchange.public.Text(16),
			paramSRPBlock:     encoded,
			paramUsername:     user.Username,
			paramUserIDForSRP: user.Username,
		},
	}}, nil
}

// verifyPasswordLocked signs the user in when the answer shows that the client
// derived the key of the exchange. The caller must hold s.mu.
func (s *MemoryStorage) verifyPasswordLocked(clientID string, responses map[string]string) (*AuthContext, error) {
	encoded := responses[paramClaimBlock]

	pending, err := s.challengeLocked(encoded, ChallengePasswordVerifier, clientID)
	if err != nil {
		return nil, err
	}

	// A claim is good once, whether or not it is right.
	delete(s.challenges, encoded)

	client, pool, user, err := s.signingInLocked(clientID, responses[paramUsername])
	if err != nil {
		return nil, err
	}

	block, blockErr := base64.StdEncoding.DecodeString(encoded)
	signature, signatureErr := base64.StdEncoding.DecodeString(responses[paramClaimSignature])

	mac := hmac.New(sha256.New, pending.key)
	for _, part := range [][]byte{
		[]byte(poolName(pool.ID)), []byte(user.Username), block, []byte(responses[paramTimestamp]),
	} {
		mac.Write(part)
	}

	if blockErr != nil || signatureErr != nil || !pending.isFor(user) || !hmac.Equal(signature, mac.Sum(nil)) {
		return nil, &ServiceError{Code: errNotAuthorized, Message: msgWrongPassword}
	}

	return s.signInLocked(client, pool, user)
}
