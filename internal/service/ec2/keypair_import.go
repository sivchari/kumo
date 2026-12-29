package ec2

import (
	"context"
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/xml"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"golang.org/x/crypto/ssh"
)

// Key pair constants.
const (
	keyTypeRSA     = "rsa"
	keyTypeED25519 = "ed25519"

	keyPairIDPrefix = "key-"

	// maxKeyNameLength is the longest key pair name, in characters.
	maxKeyNameLength = 255

	// Moduli an imported RSA key may have, in bits (the bounds of the lengths
	// the EC2 User Guide lists: 1024, 2048 and 4096).
	minImportedRSABits = 1024
	maxImportedRSABits = 4096

	// maxPublicKeyMaterialBytes bounds the public key an import reads. The
	// longest key allowed, a 4096-bit RSA key, is well below it.
	maxPublicKeyMaterialBytes = 4096

	rfc4716Begin = "---- BEGIN SSH2 PUBLIC KEY ----"
	rfc4716End   = "---- END SSH2 PUBLIC KEY ----"

	errCodeInvalidKeyFormat     = "InvalidKey.Format"
	errCodeInvalidKeyPairFormat = "InvalidKeyPair.Format"
	errCodeInvalidKeyPairDup    = "InvalidKeyPair.Duplicate"

	keyFormatMessage = "Key is not in valid OpenSSH public key format"
)

// importedKey is a public key an import can take.
type importedKey struct {
	keyType     string
	fingerprint string
	// publicKey is the key as the OpenSSH line, commented with the key pair name.
	publicKey string
}

func invalidKeyFormat() error {
	return &Error{Code: errCodeInvalidKeyFormat, Message: keyFormatMessage}
}

// checkKeyName rejects a key pair name EC2 does not take: up to 255 ASCII
// characters.
func checkKeyName(name string) error {
	if len(name) > maxKeyNameLength || strings.ContainsFunc(name, func(r rune) bool { return r > 127 }) {
		return &Error{
			Code: errCodeInvalidKeyPairFormat,
			Message: fmt.Sprintf("Value (%s) for parameter keyName is invalid. "+
				"A key pair name accepts at most %d ASCII characters", name, maxKeyNameLength),
		}
	}

	return nil
}

// parsePublicKeyMaterial reads the one RSA or ED25519 public key an import
// carries, either as the OpenSSH line "type base64 [comment]" or, for RSA, as
// an RFC 4716 file. Anything else, including a key of another algorithm, a
// second key or text around the key, is not a key EC2 can take.
func parsePublicKeyMaterial(material []byte, keyName string) (*importedKey, error) {
	if len(material) > maxPublicKeyMaterialBytes {
		return nil, invalidKeyFormat()
	}

	text := strings.TrimRight(string(material), " \t\r\n")

	var (
		key        ssh.PublicKey
		fromOpenSS = !strings.ContainsAny(text, "\r\n")
	)

	if fromOpenSS {
		key = parseOpenSSHLine(text)
	} else {
		key = parseRFC4716(text)
	}

	if key == nil {
		return nil, invalidKeyFormat()
	}

	cryptoKey, ok := key.(ssh.CryptoPublicKey)
	if !ok {
		return nil, invalidKeyFormat()
	}

	switch pub := cryptoKey.CryptoPublicKey().(type) {
	case *rsa.PublicKey:
		return importedRSAKey(pub, key, keyName)
	default:
		// An ED25519 public key is read in the OpenSSH form only.
		if key.Type() != ssh.KeyAlgoED25519 || !fromOpenSS {
			return nil, invalidKeyFormat()
		}

		return &importedKey{
			keyType:     keyTypeED25519,
			fingerprint: ed25519Fingerprint(key),
			publicKey:   openSSHLine(key, keyName),
		}, nil
	}
}

// ed25519Fingerprint is the base64 SHA-256 digest of the public key, which EC2
// gives an ED25519 key pair whether it was created or imported.
func ed25519Fingerprint(key ssh.PublicKey) string {
	sum := sha256.Sum256(key.Marshal())

	return base64.StdEncoding.EncodeToString(sum[:])
}

// importedRSAKey checks the RSA key and fingerprints it as AWS does for an
// imported key: the MD5 digest of the DER SubjectPublicKeyInfo, the value
// "openssl rsa -pubin -outform DER | openssl md5 -c" prints.
func importedRSAKey(pub *rsa.PublicKey, key ssh.PublicKey, keyName string) (*importedKey, error) {
	bits := pub.N.BitLen()
	if bits < minImportedRSABits || bits > maxImportedRSABits || pub.N.Bit(0) == 0 || pub.E <= 1 || pub.E%2 == 0 {
		return nil, invalidKeyFormat()
	}

	der, err := x509.MarshalPKIXPublicKey(pub)
	if err != nil {
		return nil, invalidKeyFormat()
	}

	sum, err := md5Digest(der)
	if err != nil {
		return nil, err
	}

	return &importedKey{
		keyType:     keyTypeRSA,
		fingerprint: colonHex(sum),
		publicKey:   openSSHLine(key, keyName),
	}, nil
}

// md5Digest returns the MD5 digest of data. AWS defines the fingerprint of an
// imported RSA key pair as an MD5 digest, so the weak hash cannot be avoided.
// It is requested through crypto.MD5, which the crypto/md5 package that
// golang.org/x/crypto/ssh links in registers.
func md5Digest(data []byte) ([]byte, error) {
	if !crypto.MD5.Available() {
		return nil, &Error{Code: errInternalError, Message: "MD5 is not available to fingerprint the key"}
	}

	h := crypto.MD5.New()
	_, _ = h.Write(data)

	return h.Sum(nil), nil
}

// colonHex formats bytes as colon-separated lowercase hex pairs.
func colonHex(b []byte) string {
	pairs := make([]string, 0, len(b))
	for _, v := range b {
		pairs = append(pairs, hex.EncodeToString([]byte{v}))
	}

	return strings.Join(pairs, ":")
}

// openSSHLine renders a public key as the OpenSSH line, commented with the
// name of the key pair.
func openSSHLine(key ssh.PublicKey, keyName string) string {
	return key.Type() + " " + base64.StdEncoding.EncodeToString(key.Marshal()) + " " + keyName
}

// parseOpenSSHLine reads "type base64 [comment]", or returns nil.
func parseOpenSSHLine(line string) ssh.PublicKey {
	fields := strings.Fields(line)
	if len(fields) < 2 {
		return nil
	}

	blob, err := base64.StdEncoding.DecodeString(fields[1])
	if err != nil {
		return nil
	}

	key, err := ssh.ParsePublicKey(blob)
	if err != nil || key.Type() != fields[0] {
		return nil
	}

	return key
}

// parseRFC4716 reads the armoured public key file format, or returns nil. A
// header is a "Name: value" line, continued while it ends in a backslash.
func parseRFC4716(text string) ssh.PublicKey {
	inner, ok := strings.CutPrefix(text, rfc4716Begin)
	if !ok {
		return nil
	}

	inner, ok = strings.CutSuffix(strings.TrimRight(inner, " \t\r\n"), rfc4716End)
	if !ok {
		return nil
	}

	var (
		body      strings.Builder
		continued bool
	)

	for line := range strings.Lines(inner) {
		line = strings.TrimSpace(line)

		switch {
		case line == "":
		case continued || strings.Contains(line, ":"):
			continued = strings.HasSuffix(line, `\`)
		default:
			body.WriteString(line)
		}
	}

	blob, err := base64.StdEncoding.DecodeString(body.String())
	if err != nil {
		return nil
	}

	key, err := ssh.ParsePublicKey(blob)
	if err != nil {
		return nil
	}

	return key
}

// ImportKeyPair stores the public key of a key pair created outside EC2.
// The pair takes its type and fingerprint from the key.
func (m *MemoryStorage) ImportKeyPair(_ context.Context, keyName string, material []byte, tags []Tag) (*KeyPair, error) {
	if err := checkKeyName(keyName); err != nil {
		return nil, err
	}

	key, err := parsePublicKeyMaterial(material, keyName)
	if err != nil {
		return nil, err
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	for _, kp := range m.KeyPairs {
		if kp.KeyName == keyName {
			return nil, &Error{
				Code:    errCodeInvalidKeyPairDup,
				Message: fmt.Sprintf("The keypair '%s' already exists", keyName),
			}
		}
	}

	kp := &KeyPair{
		KeyName:        keyName,
		KeyFingerprint: key.fingerprint,
		KeyPairID:      newResourceID(keyPairIDPrefix),
		KeyType:        key.keyType,
		PublicKey:      key.publicKey,
		CreateTime:     time.Now(),
		Tags:           slices.Clone(tags),
	}

	m.KeyPairs[kp.KeyPairID] = kp

	m.saveLocked()

	return kp.clone(), nil
}

// XMLImportKeyPairResponse is the XML response for ImportKeyPair.
type XMLImportKeyPairResponse struct {
	XMLName        xml.Name   `xml:"ImportKeyPairResponse"`
	Xmlns          string     `xml:"xmlns,attr"`
	RequestID      string     `xml:"requestId"`
	KeyName        string     `xml:"keyName"`
	KeyFingerprint string     `xml:"keyFingerprint"`
	KeyPairID      string     `xml:"keyPairId"`
	TagSet         *XMLTagSet `xml:"tagSet,omitempty"`
}

// ImportKeyPair handles the ImportKeyPair action. PublicKeyMaterial arrives
// base64 encoded, as the Query protocol carries a blob.
func (s *Service) ImportKeyPair(w http.ResponseWriter, r *http.Request) {
	if !decodeEC2Form(w, r) {
		return
	}

	keyName, encoded := r.Form.Get("KeyName"), r.Form.Get("PublicKeyMaterial")

	if !requireEC2Parameter(w, keyName == "", "KeyName") || !requireEC2Parameter(w, encoded == "", "PublicKeyMaterial") {
		return
	}

	material, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		handleError(w, invalidKeyFormat())

		return
	}

	kp, err := s.storage.ImportKeyPair(r.Context(), keyName, material, parseTagSpecificationsForResourceType(r.Form, resourceTypeKeyPair))
	if err != nil {
		handleError(w, err)

		return
	}

	resp := XMLImportKeyPairResponse{
		Xmlns:          ec2XMLNS,
		RequestID:      uuid.New().String(),
		KeyName:        kp.KeyName,
		KeyFingerprint: kp.KeyFingerprint,
		KeyPairID:      kp.KeyPairID,
	}

	if len(kp.Tags) > 0 {
		set := convertToXMLTagSet(kp.Tags)
		resp.TagSet = &set
	}

	writeEC2XMLResponse(w, resp)
}
