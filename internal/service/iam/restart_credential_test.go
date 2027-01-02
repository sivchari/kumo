package iam

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"math/big"
	"net/http"
	"regexp"
	"strings"
	"testing"

	"github.com/sivchari/kumo/internal/service"
)

// testKeyAndCertificate returns a fresh RSA public key and a certificate of it,
// both in PEM form.
func testKeyAndCertificate(t *testing.T) (string, string) {
	t.Helper()

	private, err := rsa.GenerateKey(rand.Reader, minRSAKeyBits)
	if err != nil {
		t.Fatal(err)
	}

	public, err := x509.MarshalPKIXPublicKey(&private.PublicKey)
	if err != nil {
		t.Fatal(err)
	}

	template := &x509.Certificate{SerialNumber: big.NewInt(1)}

	certificate, err := x509.CreateCertificate(rand.Reader, template, template, &private.PublicKey, private)
	if err != nil {
		t.Fatal(err)
	}

	return string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: public})),
		string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: certificate}))
}

// createOneOfEveryCredential is createOneOfEverything for the credentials of
// users and what belongs to the account.
func createOneOfEveryCredential(t *testing.T, svc *Service) [][]string {
	t.Helper()

	const (
		user   = "UserName=c"
		linked = "RoleName=AWSServiceRoleForECS"
	)

	account := "arn:aws:iam::" + service.AccountID()
	virtual, free := "SerialNumber="+account+":mfa/held", "SerialNumber="+account+":mfa/free"
	provider := "SAMLProviderArn=" + account + ":saml-provider/s"
	metadata := `SAMLMetadataDocument=<EntityDescriptor validUntil="2040-01-02T03:04:05Z"><!--` +
		strings.Repeat("x", minSAMLMetadataLength) + `--></EntityDescriptor>`
	key, certificate := testKeyAndCertificate(t)

	for _, write := range [][]string{
		{createUser, user},
		{"Action=CreateServiceSpecificCredential", user, "ServiceName=codecommit.amazonaws.com"},
		{"Action=UploadSigningCertificate", user, "CertificateBody=" + certificate},
		{"Action=CreateVirtualMFADevice", "VirtualMFADeviceName=held", "Tags.member.1.Key=k", "Tags.member.1.Value=v"},
		{"Action=CreateVirtualMFADevice", "VirtualMFADeviceName=free"},
		{"Action=EnableMFADevice", user, virtual, "AuthenticationCode1=123456", "AuthenticationCode2=654321"},
		{"Action=CreateAccountAlias", "AccountAlias=kept"},
		{"Action=CreateSAMLProvider", "Name=s", metadata},
		{"Action=CreateServiceLinkedRole", "AWSServiceName=ecs.amazonaws.com"},
		{"Action=CreateServiceLinkedRole", "AWSServiceName=rds.amazonaws.com"},
	} {
		answer(t, svc, write...)
	}

	uploaded := answer(t, svc, "Action=UploadSSHPublicKey", user, "SSHPublicKeyBody="+key)
	keyID := "SSHPublicKeyId=" + regexp.MustCompile(`<SSHPublicKeyId>([^<]+)`).FindStringSubmatch(uploaded)[1]
	deleted := answer(t, svc, "Action=DeleteServiceLinkedRole", "RoleName=AWSServiceRoleForRDS")
	task := "DeletionTaskId=" + regexp.MustCompile(`<DeletionTaskId>([^<]+)`).FindStringSubmatch(deleted)[1]

	return [][]string{
		{"Action=GetSSHPublicKey", user, keyID, "Encoding=SSH"},
		{"Action=ListSigningCertificates", user},
		{"Action=ListServiceSpecificCredentials", user},
		{"Action=ListMFADevices", user},
		{"Action=ListVirtualMFADevices"},
		{"Action=ListMFADeviceTags", virtual},
		{"Action=ListMFADeviceTags", free},
		{"Action=ListAccountAliases"},
		{"Action=GetAccountSummary"},
		{"Action=GetSAMLProvider", provider},
		{getRole, linked},
		{"Action=GetServiceLinkedRoleDeletionStatus", task},
	}
}

// TestService_RestartKeepsEveryCredential reads the credentials of users and
// the account settings before and after a restart from the data directory.
func TestService_RestartKeepsEveryCredential(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	svc := New(NewMemoryStorage(WithDataDir(dir)))
	reads := createOneOfEveryCredential(t, svc)

	before := make([]string, len(reads))
	for i, read := range reads {
		before[i] = answer(t, svc, read...)
	}

	if err := svc.Close(); err != nil {
		t.Fatal(err)
	}

	restarted := New(NewMemoryStorage(WithDataDir(dir)))

	for i, read := range reads {
		if after := answer(t, restarted, read...); after != before[i] {
			t.Errorf("%v changed:\n before %s\n after  %s", read, before[i], after)
		}
	}

	// A service-linked role is still one.
	w := callQuery(t, restarted, "Action=DeleteRole", "RoleName=AWSServiceRoleForECS")
	if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), errUnmodifiableEntity) {
		t.Errorf("DeleteRole after the restart: %d %s", w.Code, w.Body.String())
	}
}
