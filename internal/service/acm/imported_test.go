package acm

import (
	"bytes"
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"math/big"
	"slices"
	"testing"
	"time"
)

// selfSignedPEM returns a certificate of the key as PEM, with the usages of
// template.
func selfSignedPEM(t *testing.T, key crypto.Signer, template *x509.Certificate) []byte {
	t.Helper()

	template.SerialNumber = big.NewInt(1)
	template.NotBefore = time.Now().Add(-time.Hour)
	template.NotAfter = time.Now().Add(time.Hour)

	der, err := x509.CreateCertificate(rand.Reader, template, template, key.Public(), key)
	if err != nil {
		t.Fatal(err)
	}

	return []byte(encodePEM(pemTypeCertificate, der))
}

func ecdsaKey(t *testing.T, curve elliptic.Curve) crypto.Signer {
	t.Helper()

	key, err := ecdsa.GenerateKey(curve, rand.Reader)
	if err != nil {
		t.Fatal(err)
	}

	return key
}

func rsaKey(t *testing.T, bits int) crypto.Signer {
	t.Helper()

	key, err := rsa.GenerateKey(rand.Reader, bits)
	if err != nil {
		t.Fatal(err)
	}

	return key
}

func importBody(t *testing.T, store *MemoryStorage, body []byte) (*Certificate, error) {
	t.Helper()

	return store.ImportCertificate(t.Context(), &ImportCertificateInput{Certificate: body, PrivateKey: []byte("key")})
}

func TestImportCertificate_KeyAlgorithm(t *testing.T) {
	t.Parallel()

	tests := []struct {
		want  string
		bits  int
		curve elliptic.Curve
	}{
		{want: keyAlgorithmRSA1024, bits: 1024},
		{want: keyAlgorithmRSA2048, bits: 2048},
		{want: keyAlgorithmRSA3072, bits: 3072},
		{want: keyAlgorithmRSA4096, bits: 4096},
		{want: keyAlgorithmECPrime256v1, curve: elliptic.P256()},
		{want: keyAlgorithmECSecp384r1, curve: elliptic.P384()},
		{want: keyAlgorithmECSecp521r1, curve: elliptic.P521()},
	}

	for _, test := range tests {
		t.Run(test.want, func(t *testing.T) {
			t.Parallel()

			var key crypto.Signer
			if test.curve != nil {
				key = ecdsaKey(t, test.curve)
			} else {
				key = rsaKey(t, test.bits)
			}

			cert, err := importBody(t, NewMemoryStorage(), selfSignedPEM(t, key, &x509.Certificate{}))
			if err != nil {
				t.Fatal(err)
			}

			if cert.KeyAlgorithm != test.want {
				t.Errorf("KeyAlgorithm = %s, want %s", cert.KeyAlgorithm, test.want)
			}
		})
	}
}

// unsupportedCertificates returns certificates of key types ACM cannot import.
func unsupportedCertificates(t *testing.T) map[string][]byte {
	t.Helper()

	_, edwards, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}

	// x509 creates no certificate of a curve it does not know, so the object
	// identifier of P-256 is turned into that of another one.
	block, _ := pem.Decode(selfSignedPEM(t, ecdsaKey(t, elliptic.P256()), &x509.Certificate{}))
	p256 := []byte{0x06, 0x08, 0x2a, 0x86, 0x48, 0xce, 0x3d, 0x03, 0x01, 0x07}
	other := append(slices.Clone(p256[:len(p256)-1]), 0x06)

	return map[string][]byte{
		"ed25519":       selfSignedPEM(t, edwards, &x509.Certificate{}),
		"P-224":         selfSignedPEM(t, ecdsaKey(t, elliptic.P224()), &x509.Certificate{}),
		"unknown curve": []byte(encodePEM(pemTypeCertificate, bytes.Replace(block.Bytes, p256, other, 1))),
	}
}

func TestImportCertificate_RefusesKeyType(t *testing.T) {
	t.Parallel()

	for name, body := range unsupportedCertificates(t) {
		store := NewMemoryStorage()

		_, err := importBody(t, store, body)

		var acmErr *Error
		if !errors.As(err, &acmErr) || acmErr.Code != errInvalidParameter {
			t.Errorf("import of a %s key: err = %v, want %s", name, err, errInvalidParameter)
		}

		if len(store.Certificates) != 0 {
			t.Errorf("certificates after a refused %s import = %d, want none", name, len(store.Certificates))
		}
	}
}

// Such a certificate could be imported before. It has no KeyAlgorithm value to
// be described with, and is listed when no key type is named.
func TestMemoryStorage_UnmarshalJSON_UnsupportedKeyType(t *testing.T) {
	t.Parallel()

	for name, body := range unsupportedCertificates(t) {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			written := NewMemoryStorage()

			cert, err := importBody(t, written, []byte("cert"))
			if err != nil {
				t.Fatal(err)
			}

			written.Certificates[cert.CertificateArn].CertificateBody = string(body)

			data, err := written.MarshalJSON()
			if err != nil {
				t.Fatal(err)
			}

			loaded := NewMemoryStorage()
			if err := loaded.UnmarshalJSON(data); err != nil {
				t.Fatal(err)
			}

			if got := loaded.Certificates[cert.CertificateArn].KeyAlgorithm; got != "" {
				t.Errorf("KeyAlgorithm = %s, want none", got)
			}

			if got := listCertificates(t, loaded, `{}`).domains; len(got) != 1 {
				t.Errorf("certificates listed by default = %q, want the imported one", got)
			}

			if got := listCertificates(t, loaded, `{"Includes":{"keyTypes":["RSA_2048"]}}`).domains; len(got) != 0 {
				t.Errorf("RSA_2048 certificates = %q, want none", got)
			}
		})
	}
}

// The domain names of usageCertificates.
const (
	signingDomain   = "signing"
	bareDomain      = "bare"
	requestedDomain = "requested"
)

// usageCertificates holds an imported certificate for code signing, one
// without usages and a requested one, each named after that.
func usageCertificates(t *testing.T) *MemoryStorage {
	t.Helper()

	store := certificatesOfAlgorithms(t)
	key := ecdsaKey(t, elliptic.P256())
	created := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

	name := func(cert *Certificate, domain string, age int) {
		stored := store.Certificates[cert.CertificateArn]
		stored.DomainName = domain
		stored.CreatedAt = created.Add(time.Duration(age) * time.Minute)
	}

	signing, err := importBody(t, store, selfSignedPEM(t, key, &x509.Certificate{
		KeyUsage:    x509.KeyUsageDigitalSignature | x509.KeyUsageContentCommitment,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageCodeSigning},
	}))
	if err != nil {
		t.Fatal(err)
	}

	bare, err := importBody(t, store, selfSignedPEM(t, key, &x509.Certificate{}))
	if err != nil {
		t.Fatal(err)
	}

	requested, err := store.RequestCertificate(t.Context(), &RequestCertificateInput{
		DomainName: requestedDomain, KeyAlgorithm: keyAlgorithmECPrime256v1,
	})
	if err != nil {
		t.Fatal(err)
	}

	name(signing, signingDomain, 3)
	name(bare, bareDomain, 2)
	name(requested, requestedDomain, 1)

	// The requested certificate is issued as soon as it is next looked at.
	store.now = func() time.Time { return time.Now().Add(time.Hour) }

	return store
}

func TestListCertificates_Usages(t *testing.T) {
	t.Parallel()

	store := usageCertificates(t)
	ec := `"keyTypes":["EC_prime256v1"]`

	tests := []struct {
		name     string
		includes string
		want     []string
	}{
		{"no usage named", ec, []string{signingDomain, bareDomain, requestedDomain}},
		{"key usage", ec + `,"keyUsage":["NON_REPUDIATION"]`, []string{signingDomain}},
		{
			"either key usage", ec + `,"keyUsage":["DIGITAL_SIGNATURE","CRL_SIGNING"]`,
			[]string{signingDomain, requestedDomain},
		},
		{"extended key usage", ec + `,"extendedKeyUsage":["TLS_WEB_SERVER_AUTHENTICATION"]`, []string{requestedDomain}},
		{"no extended key usage", ec + `,"extendedKeyUsage":["NONE"]`, []string{bareDomain}},
		{
			"both fields", ec + `,"keyUsage":["DIGITAL_SIGNATURE"],"extendedKeyUsage":["CODE_SIGNING"]`,
			[]string{signingDomain},
		},
		{"any key usage", ec + `,"keyUsage":["ANY"]`, []string{signingDomain, bareDomain, requestedDomain}},
		{
			"any extended key usage", ec + `,"extendedKeyUsage":["CODE_SIGNING","ANY"]`,
			[]string{signingDomain, bareDomain, requestedDomain},
		},
		{
			"any of one field only", ec + `,"keyUsage":["ANY"],"extendedKeyUsage":["CODE_SIGNING"]`,
			[]string{signingDomain},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			body := `{"Includes":{` + test.includes + `}}`

			page := listCertificates(t, store, body)
			if !slices.Equal(page.domains, test.want) {
				t.Errorf("ListCertificates(%s) = %q, want %q", body, page.domains, test.want)
			}
		})
	}

	for _, body := range []string{`{"Includes":{"keyUsage":["SIGNING"]}}`, `{"Includes":{"extendedKeyUsage":["SIGNING"]}}`} {
		if page := listCertificates(t, store, body); page.errType != errInvalidParameter {
			t.Errorf("ListCertificates(%s) = %d %q, want %s", body, page.status, page.errType, errInvalidParameter)
		}
	}

	token := listCertificates(t, store, `{"Includes":{`+ec+`,"keyUsage":["DIGITAL_SIGNATURE"]},"MaxItems":1}`).nextToken
	if page := listCertificates(t, store, `{"Includes":{`+ec+`},"NextToken":"`+token+`"}`); page.errType != errInvalidArgs {
		t.Errorf("token of another key usage filter = %d %q, want %s", page.status, page.errType, errInvalidArgs)
	}
}

// A snapshot written before kept RSA_2048 and no usages for every certificate.
func TestMemoryStorage_UnmarshalJSON_DescribesCertificates(t *testing.T) {
	t.Parallel()

	written := usageCertificates(t)
	page := listCertificates(t, written, `{"Includes":{"keyTypes":["EC_prime256v1"]}}`)

	if len(page.domains) != 3 {
		t.Fatalf("certificates before saving = %q, want three", page.domains)
	}

	for _, cert := range written.Certificates {
		cert.KeyUsages, cert.ExtendedKeyUsages = nil, nil

		if cert.Type == certificateTypeImported {
			cert.KeyAlgorithm = keyAlgorithmRSA2048
		}
	}

	data, err := written.MarshalJSON()
	if err != nil {
		t.Fatal(err)
	}

	loaded := NewMemoryStorage()
	if err := loaded.UnmarshalJSON(data); err != nil {
		t.Fatal(err)
	}

	for body, want := range map[string][]string{
		`{"Includes":{"keyTypes":["EC_prime256v1"],"keyUsage":["DIGITAL_SIGNATURE"]}}`: {signingDomain, requestedDomain},
		`{"Includes":{"keyTypes":["RSA_2048"]}}`:                                       {},
	} {
		if got := listCertificates(t, loaded, body).domains; !slices.Equal(got, want) {
			t.Errorf("after loading, ListCertificates(%s) = %q, want %q", body, got, want)
		}
	}
}
