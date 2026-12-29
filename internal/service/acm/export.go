package acm

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509/pkix"
	"encoding/asn1"
	"encoding/pem"
	"errors"
	"fmt"
	"slices"
	"unicode"
)

// Limits of the Passphrase of ExportCertificate.
// https://docs.aws.amazon.com/acm/latest/APIReference/API_ExportCertificate.html
const (
	minPassphraseLength = 4
	maxPassphraseLength = 128
)

// renewalEligible is the RenewalEligibility of a certificate RenewCertificate
// renews: a private one that has been exported.
const renewalEligible = "ELIGIBLE"

// pemTypeEncryptedKey is the PEM block type of an encrypted PKCS #8 key.
const pemTypeEncryptedKey = "ENCRYPTED PRIVATE KEY"

// The exported key is encrypted with PBES2: a key derived from the passphrase
// by PBKDF2 with HMAC-SHA-256 encrypts it with AES-256 in CBC mode (RFC 8018).
var (
	oidPBES2          = asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 5, 13}
	oidPBKDF2         = asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 5, 12}
	oidHMACWithSHA256 = asn1.ObjectIdentifier{1, 2, 840, 113549, 2, 9}
	oidAES256CBC      = asn1.ObjectIdentifier{2, 16, 840, 1, 101, 3, 4, 1, 42}
)

const (
	pbkdf2Iterations = 2048
	saltLength       = 16
	aes256KeyLength  = 32
)

type pbkdf2Params struct {
	Salt       []byte
	Iterations int
	PRF        pkix.AlgorithmIdentifier
}

type pbes2Params struct {
	KeyDerivation pkix.AlgorithmIdentifier
	Encryption    pkix.AlgorithmIdentifier
}

type encryptedPrivateKeyInfo struct {
	Algorithm pkix.AlgorithmIdentifier
	Data      []byte
}

// ExportCertificate returns a certificate, its chain and its private key
// encrypted under the passphrase. It exports the certificates a private CA
// issued and the public ones requested with Export enabled.
func (s *MemoryStorage) ExportCertificate(ctx context.Context, arn string, passphrase []byte) (*ExportCertificateOutput, error) {
	if err := checkPassphrase(passphrase); err != nil {
		return nil, err
	}

	cert, err := s.DescribeCertificate(ctx, arn)
	if err != nil {
		return nil, err
	}

	if !exportable(cert) {
		return nil, invalidRequest(fmt.Sprintf("Certificate ARN: %s is not an export enabled certificate", arn))
	}

	// GetCertificate generates the key and the certificate when they are
	// still owed, and refuses a certificate that is not issued.
	cert, err = s.GetCertificate(ctx, arn)
	if err != nil {
		return nil, err
	}

	block, _ := pem.Decode([]byte(cert.PrivateKey))
	if block == nil {
		return nil, errors.New("the certificate has no private key")
	}

	privateKey, err := encryptPrivateKey(block.Bytes, passphrase)
	if err != nil {
		return nil, err
	}

	s.markExported(arn)

	return &ExportCertificateOutput{
		Certificate:      cert.CertificateBody,
		CertificateChain: cert.CertificateChain,
		PrivateKey:       privateKey,
	}, nil
}

func (s *MemoryStorage) markExported(arn string) {
	s.mu.Lock()
	defer s.mu.Unlock()

	cert, ok := s.Certificates[arn]
	if !ok {
		return
	}

	cert.Exported = true
	if cert.Type == certificateTypePrivate {
		cert.RenewalEligibility = renewalEligible
	}

	s.saveLocked()
}

// exportable reports whether ExportCertificate exports cert.
func exportable(cert *Certificate) bool {
	switch cert.Type {
	case certificateTypePrivate:
		return true
	case certificateTypeAmazonIssued:
		return cert.Options != nil && cert.Options.Export == optionEnabled
	default:
		return false
	}
}

// checkPassphrase fails a passphrase of another length than 4 to 128, or with
// a character that is not ASCII or is #, $ or %.
func checkPassphrase(passphrase []byte) error {
	forbidden := func(b byte) bool { return b > unicode.MaxASCII || b == '#' || b == '$' || b == '%' }

	if len(passphrase) < minPassphraseLength || len(passphrase) > maxPassphraseLength || slices.ContainsFunc(passphrase, forbidden) {
		return invalidRequest(fmt.Sprintf("Passphrase must be %d to %d ASCII characters other than #, $ and %%",
			minPassphraseLength, maxPassphraseLength))
	}

	return nil
}

// encryptPrivateKey returns the PKCS #8 key der as a PEM encrypted PKCS #8 key.
func encryptPrivateKey(der, passphrase []byte) (string, error) {
	random := make([]byte, saltLength+aes.BlockSize)
	if _, err := rand.Read(random); err != nil {
		return "", fmt.Errorf("failed to generate a salt: %w", err)
	}

	salt, iv := random[:saltLength], random[saltLength:]

	key, err := pbkdf2.Key(sha256.New, string(passphrase), salt, pbkdf2Iterations, aes256KeyLength)
	if err != nil {
		return "", fmt.Errorf("failed to derive the encryption key: %w", err)
	}

	block, err := aes.NewCipher(key)
	if err != nil {
		return "", fmt.Errorf("failed to create the cipher: %w", err)
	}

	// PKCS #7 padding: n bytes of n fill the last block.
	padding := aes.BlockSize - len(der)%aes.BlockSize
	data := slices.Concat(der, slices.Repeat([]byte{byte(padding)}, padding))
	cipher.NewCBCEncrypter(block, iv).CryptBlocks(data, data)

	encrypted, err := marshalEncryptedKey(salt, iv, data)
	if err != nil {
		return "", fmt.Errorf("failed to encode the encrypted key: %w", err)
	}

	return encodePEM(pemTypeEncryptedKey, encrypted), nil
}

// marshalEncryptedKey encodes data, encrypted as encryptPrivateKey does, as an
// EncryptedPrivateKeyInfo.
func marshalEncryptedKey(salt, iv, data []byte) ([]byte, error) {
	algorithm := func(oid asn1.ObjectIdentifier, params any) (pkix.AlgorithmIdentifier, error) {
		der, err := asn1.Marshal(params)
		if err != nil {
			return pkix.AlgorithmIdentifier{}, fmt.Errorf("failed to encode the parameters of %s: %w", oid, err)
		}

		return pkix.AlgorithmIdentifier{Algorithm: oid, Parameters: asn1.RawValue{FullBytes: der}}, nil
	}

	derivation, derivationErr := algorithm(oidPBKDF2, pbkdf2Params{
		Salt:       salt,
		Iterations: pbkdf2Iterations,
		PRF:        pkix.AlgorithmIdentifier{Algorithm: oidHMACWithSHA256, Parameters: asn1.NullRawValue},
	})
	encryption, encryptionErr := algorithm(oidAES256CBC, iv)

	scheme, schemeErr := algorithm(oidPBES2, pbes2Params{KeyDerivation: derivation, Encryption: encryption})
	if err := errors.Join(derivationErr, encryptionErr, schemeErr); err != nil {
		return nil, fmt.Errorf("failed to encode the encryption scheme: %w", err)
	}

	der, err := asn1.Marshal(encryptedPrivateKeyInfo{Algorithm: scheme, Data: data})
	if err != nil {
		return nil, fmt.Errorf("failed to encode the key: %w", err)
	}

	return der, nil
}
