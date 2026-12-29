package ec2

import (
	"crypto"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"fmt"

	"golang.org/x/crypto/ssh"
)

// createdRSABits is the modulus of the RSA keys EC2 creates.
const createdRSABits = 2048

// createdKey is a key pair kumo generated, with the private key in the format
// EC2 hands out. The fingerprints are those of
// https://docs.aws.amazon.com/AWSEC2/latest/UserGuide/verify-keys.html
type createdKey struct {
	importedKey

	material string
}

// newKey generates a key pair of the key type, which is RSA when empty.
func newKey(keyType, keyName string) (*createdKey, error) {
	switch keyType {
	case "", keyTypeRSA:
		return newRSAKey(keyName)
	case keyTypeED25519:
		return newED25519Key(keyName)
	default:
		return nil, &Error{
			Code:    errInvalidParameter,
			Message: fmt.Sprintf("Value (%s) for parameter keyType is invalid", keyType),
		}
	}
}

// newRSAKey generates an RSA key, whose private key is PKCS#1 PEM and whose
// fingerprint is the SHA-1 digest of the private key in PKCS#8.
func newRSAKey(keyName string) (*createdKey, error) {
	private, err := rsa.GenerateKey(rand.Reader, createdRSABits)
	if err != nil {
		return nil, fmt.Errorf("failed to generate an RSA key: %w", err)
	}

	public, err := ssh.NewPublicKey(&private.PublicKey)
	if err != nil {
		return nil, fmt.Errorf("failed to encode the public key: %w", err)
	}

	der, err := x509.MarshalPKCS8PrivateKey(private)
	if err != nil {
		return nil, fmt.Errorf("failed to encode the private key: %w", err)
	}

	sum, err := sha1Digest(der)
	if err != nil {
		return nil, err
	}

	material := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(private)})

	return &createdKey{
		importedKey: importedKey{keyType: keyTypeRSA, fingerprint: colonHex(sum), publicKey: openSSHLine(public, keyName)},
		material:    string(material),
	}, nil
}

// newED25519Key generates an ED25519 key, whose private key is in the OpenSSH
// format and whose fingerprint is that of an imported one.
func newED25519Key(keyName string) (*createdKey, error) {
	publicKey, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, fmt.Errorf("failed to generate an ED25519 key: %w", err)
	}

	public, err := ssh.NewPublicKey(publicKey)
	if err != nil {
		return nil, fmt.Errorf("failed to encode the public key: %w", err)
	}

	block, err := ssh.MarshalPrivateKey(private, keyName)
	if err != nil {
		return nil, fmt.Errorf("failed to encode the private key: %w", err)
	}

	return &createdKey{
		importedKey: importedKey{
			keyType:     keyTypeED25519,
			fingerprint: ed25519Fingerprint(public),
			publicKey:   openSSHLine(public, keyName),
		},
		material: string(pem.EncodeToMemory(block)),
	}, nil
}

// sha1Digest returns the SHA-1 digest of data. AWS defines the fingerprint of a
// created RSA key pair as a SHA-1 digest, so the weak hash cannot be avoided.
// It is requested through crypto.SHA1, which the crypto/sha1 package that
// golang.org/x/crypto/ssh links in registers.
func sha1Digest(data []byte) ([]byte, error) {
	if !crypto.SHA1.Available() {
		return nil, &Error{Code: errInternalError, Message: "SHA-1 is not available to fingerprint the key"}
	}

	h := crypto.SHA1.New()
	_, _ = h.Write(data)

	return h.Sum(nil), nil
}
