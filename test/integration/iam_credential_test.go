//go:build integration

package integration

import (
	"context"
	"crypto/md5"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/binary"
	"encoding/pem"
	"fmt"
	"math/big"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/iam"
	"github.com/aws/aws-sdk-go-v2/service/iam/types"
	"github.com/sivchari/golden"
)

// iamSSHKey is a fresh RSA key in the forms UploadSSHPublicKey reads and
// GetSSHPublicKey reports.
type iamSSHKey struct {
	ssh, pem, fingerprint string
}

func newIAMSSHKey(t *testing.T, bits int) iamSSHKey {
	t.Helper()

	private, err := rsa.GenerateKey(rand.Reader, bits)
	if err != nil {
		t.Fatal(err)
	}

	// mpint is the signed big-endian integer of the SSH wire format.
	mpint := func(n *big.Int) []byte {
		b := n.Bytes()
		if len(b) > 0 && b[0]&0x80 != 0 {
			b = append([]byte{0}, b...)
		}

		return b
	}

	var wire []byte
	for _, field := range [][]byte{[]byte("ssh-rsa"), mpint(big.NewInt(int64(private.E))), mpint(private.N)} {
		wire = append(binary.BigEndian.AppendUint32(wire, uint32(len(field))), field...)
	}

	der, err := x509.MarshalPKIXPublicKey(&private.PublicKey)
	if err != nil {
		t.Fatal(err)
	}

	sum := md5.Sum(wire)
	fingerprint := strings.ReplaceAll(fmt.Sprintf("% x", sum[:]), " ", ":")

	return iamSSHKey{
		ssh:         "ssh-rsa " + base64.StdEncoding.EncodeToString(wire),
		pem:         string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der})),
		fingerprint: fingerprint,
	}
}

// newIAMCertificate returns a fresh self-signed certificate in PEM form.
func newIAMCertificate(t *testing.T) string {
	t.Helper()

	private, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}

	template := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "iam-integration"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
	}

	der, err := x509.CreateCertificate(rand.Reader, template, template, &private.PublicKey, private)
	if err != nil {
		t.Fatal(err)
	}

	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
}

// removeIAMCredentials removes every credential of a user, ignoring every
// error.
func removeIAMCredentials(client *iam.Client, name string) {
	ctx := context.Background()
	user := aws.String(name)

	if keys, err := client.ListSSHPublicKeys(ctx, &iam.ListSSHPublicKeysInput{UserName: user}); err == nil {
		for _, k := range keys.SSHPublicKeys {
			_, _ = client.DeleteSSHPublicKey(ctx, &iam.DeleteSSHPublicKeyInput{UserName: user, SSHPublicKeyId: k.SSHPublicKeyId})
		}
	}

	if certificates, err := client.ListSigningCertificates(ctx, &iam.ListSigningCertificatesInput{UserName: user}); err == nil {
		for _, c := range certificates.Certificates {
			_, _ = client.DeleteSigningCertificate(ctx, &iam.DeleteSigningCertificateInput{UserName: user, CertificateId: c.CertificateId})
		}
	}

	if credentials, err := client.ListServiceSpecificCredentials(ctx, &iam.ListServiceSpecificCredentialsInput{UserName: user}); err == nil {
		for _, c := range credentials.ServiceSpecificCredentials {
			_, _ = client.DeleteServiceSpecificCredential(ctx, &iam.DeleteServiceSpecificCredentialInput{
				UserName: user, ServiceSpecificCredentialId: c.ServiceSpecificCredentialId,
			})
		}
	}

	if devices, err := client.ListMFADevices(ctx, &iam.ListMFADevicesInput{UserName: user}); err == nil {
		for _, d := range devices.MFADevices {
			_, _ = client.DeactivateMFADevice(ctx, &iam.DeactivateMFADeviceInput{UserName: user, SerialNumber: d.SerialNumber})
			_, _ = client.DeleteVirtualMFADevice(ctx, &iam.DeleteVirtualMFADeviceInput{SerialNumber: d.SerialNumber})
		}
	}
}

// createIAMCredentialUser is createIAMTestUser for a user that also holds
// credentials when the test ends.
func createIAMCredentialUser(t *testing.T, client *iam.Client, name string) {
	t.Helper()

	createIAMTestUser(t, client, name)
	t.Cleanup(func() { removeIAMCredentials(client, name) })
}

// TestIAM_SSHPublicKeys uploads keys in both forms, reads them back in the
// other one and turns one off.
func TestIAM_SSHPublicKeys(t *testing.T) {
	client := newIAMClient(t)
	ctx := t.Context()
	user := aws.String("iam-ssh-user")
	refused := iamRefusals{}

	createIAMCredentialUser(t, client, *user)

	first, second := newIAMSSHKey(t, 2048), newIAMSSHKey(t, 2048)
	upload := func(body string) (*iam.UploadSSHPublicKeyOutput, error) {
		return client.UploadSSHPublicKey(ctx, &iam.UploadSSHPublicKeyInput{UserName: user, SSHPublicKeyBody: aws.String(body)})
	}
	get := func(id *string, encoding types.EncodingType) *types.SSHPublicKey {
		return iamOK[*iam.GetSSHPublicKeyOutput](t)(client.GetSSHPublicKey(ctx, &iam.GetSSHPublicKeyInput{
			UserName: user, SSHPublicKeyId: id, Encoding: encoding,
		})).SSHPublicKey
	}

	uploaded := iamOK[*iam.UploadSSHPublicKeyOutput](t)(upload(first.ssh + " someone@example.com\n")).SSHPublicKey
	fromPEM := iamOK[*iam.UploadSSHPublicKeyOutput](t)(upload(second.pem)).SSHPublicKey

	if !strings.HasPrefix(aws.ToString(uploaded.SSHPublicKeyId), "APKA") {
		t.Errorf("SSHPublicKeyId %q: want the prefix APKA", aws.ToString(uploaded.SSHPublicKeyId))
	}

	for _, want := range []struct {
		id  *string
		key iamSSHKey
	}{{uploaded.SSHPublicKeyId, first}, {fromPEM.SSHPublicKeyId, second}} {
		asSSH, asPEM := get(want.id, types.EncodingTypeSsh), get(want.id, types.EncodingTypePem)

		if got := aws.ToString(asSSH.SSHPublicKeyBody); got != want.key.ssh {
			t.Errorf("SSH body = %q, want %q", got, want.key.ssh)
		}

		if got := aws.ToString(asPEM.SSHPublicKeyBody); got != want.key.pem {
			t.Errorf("PEM body = %q, want %q", got, want.key.pem)
		}

		if got := aws.ToString(asSSH.Fingerprint); got != want.key.fingerprint {
			t.Errorf("Fingerprint = %q, want %q", got, want.key.fingerprint)
		}
	}

	iamOK[*iam.UpdateSSHPublicKeyOutput](t)(client.UpdateSSHPublicKey(ctx, &iam.UpdateSSHPublicKeyInput{
		UserName: user, SSHPublicKeyId: uploaded.SSHPublicKeyId, Status: types.StatusTypeInactive,
	}))

	if got := get(uploaded.SSHPublicKeyId, types.EncodingTypeSsh).Status; got != types.StatusTypeInactive {
		t.Errorf("Status = %q after turning the key off", got)
	}

	listed := iamOK[*iam.ListSSHPublicKeysOutput](t)(client.ListSSHPublicKeys(ctx, &iam.ListSSHPublicKeysInput{UserName: user}))
	if len(listed.SSHPublicKeys) != 2 {
		t.Errorf("listed %d keys, want 2", len(listed.SSHPublicKeys))
	}

	_, err := upload(first.ssh)
	refused.add(t, "same_key", err)
	_, err = upload(newIAMSSHKey(t, 1024).ssh)
	refused.add(t, "short_key", err)
	_, err = upload("ssh-rsa not-a-key")
	refused.add(t, "not_a_key", err)
	_, err = client.GetSSHPublicKey(ctx, &iam.GetSSHPublicKeyInput{
		UserName: user, SSHPublicKeyId: aws.String("APKAIAMMISSING00000"), Encoding: types.EncodingTypeSsh,
	})
	refused.add(t, "unknown_id", err)

	iamOK[*iam.DeleteSSHPublicKeyOutput](t)(client.DeleteSSHPublicKey(ctx, &iam.DeleteSSHPublicKeyInput{
		UserName: user, SSHPublicKeyId: uploaded.SSHPublicKeyId,
	}))

	_, err = client.DeleteSSHPublicKey(ctx, &iam.DeleteSSHPublicKeyInput{UserName: user, SSHPublicKeyId: uploaded.SSHPublicKeyId})
	if got := iamErrorOf(t, err); got.Code != "NoSuchEntity" {
		t.Errorf("deleting a deleted key: %+v", got)
	}

	golden.New(t).Assert(t.Name()+"_refused", refused)
}

// TestIAM_SigningCertificates keeps certificates as uploaded, two per user and
// none shared between users.
func TestIAM_SigningCertificates(t *testing.T) {
	client := newIAMClient(t)
	ctx := t.Context()
	user, other := aws.String("iam-cert-user"), aws.String("iam-cert-other")
	refused := iamRefusals{}

	createIAMCredentialUser(t, client, *user)
	createIAMCredentialUser(t, client, *other)

	body := newIAMCertificate(t)
	upload := func(name *string, body string) (*iam.UploadSigningCertificateOutput, error) {
		return client.UploadSigningCertificate(ctx, &iam.UploadSigningCertificateInput{UserName: name, CertificateBody: aws.String(body)})
	}
	list := func() []types.SigningCertificate {
		return iamOK[*iam.ListSigningCertificatesOutput](t)(client.ListSigningCertificates(ctx, &iam.ListSigningCertificatesInput{UserName: user})).Certificates
	}

	id := iamOK[*iam.UploadSigningCertificateOutput](t)(upload(user, body)).Certificate.CertificateId

	_, err := upload(other, body)
	refused.add(t, "held_by_another_user", err)
	_, err = upload(user, "-----BEGIN CERTIFICATE-----\nnot one\n-----END CERTIFICATE-----\n")
	refused.add(t, "malformed", err)

	iamOK[*iam.UpdateSigningCertificateOutput](t)(client.UpdateSigningCertificate(ctx, &iam.UpdateSigningCertificateInput{
		UserName: user, CertificateId: id, Status: types.StatusTypeInactive,
	}))

	if got := list(); len(got) != 1 || aws.ToString(got[0].CertificateBody) != body || got[0].Status != types.StatusTypeInactive {
		t.Errorf("certificates = %+v, want the inactive one as uploaded", got)
	}

	iamOK[*iam.UploadSigningCertificateOutput](t)(upload(user, newIAMCertificate(t)))

	_, err = upload(user, newIAMCertificate(t))
	refused.add(t, "third", err)

	iamOK[*iam.DeleteSigningCertificateOutput](t)(client.DeleteSigningCertificate(ctx, &iam.DeleteSigningCertificateInput{
		UserName: user, CertificateId: id,
	}))

	if got := list(); len(got) != 1 || aws.ToString(got[0].CertificateId) == aws.ToString(id) {
		t.Errorf("certificates = %+v after deleting the first", got)
	}

	golden.New(t).Assert(t.Name()+"_refused", refused)
}

// TestIAM_ServiceSpecificCredentials issues Git credentials, which show their
// password only when created or reset.
func TestIAM_ServiceSpecificCredentials(t *testing.T) {
	client := newIAMClient(t)
	ctx := t.Context()
	user := aws.String("iam-git-user")
	codecommit, keyspaces := aws.String("codecommit.amazonaws.com"), aws.String("cassandra.amazonaws.com")
	refused := iamRefusals{}

	createIAMCredentialUser(t, client, *user)

	create := func(service *string) (*iam.CreateServiceSpecificCredentialOutput, error) {
		return client.CreateServiceSpecificCredential(ctx, &iam.CreateServiceSpecificCredentialInput{UserName: user, ServiceName: service})
	}
	list := func(input *iam.ListServiceSpecificCredentialsInput) []types.ServiceSpecificCredentialMetadata {
		return iamOK[*iam.ListServiceSpecificCredentialsOutput](t)(client.ListServiceSpecificCredentials(ctx, input)).ServiceSpecificCredentials
	}
	ofUser := &iam.ListServiceSpecificCredentialsInput{UserName: user}

	first := iamOK[*iam.CreateServiceSpecificCredentialOutput](t)(create(codecommit)).ServiceSpecificCredential
	second := iamOK[*iam.CreateServiceSpecificCredentialOutput](t)(create(codecommit)).ServiceSpecificCredential
	iamOK[*iam.CreateServiceSpecificCredentialOutput](t)(create(keyspaces))

	golden.New(t, golden.WithIgnoreFields("CreateDate", "ServicePassword", "ServiceSpecificCredentialId")).
		Assert(t.Name()+"_created", []any{first, second})

	if aws.ToString(first.ServicePassword) == "" || aws.ToString(first.ServicePassword) == aws.ToString(second.ServicePassword) {
		t.Error("want a password of its own for each credential")
	}

	reset := iamOK[*iam.ResetServiceSpecificCredentialOutput](t)(client.ResetServiceSpecificCredential(ctx, &iam.ResetServiceSpecificCredentialInput{
		UserName: user, ServiceSpecificCredentialId: first.ServiceSpecificCredentialId,
	})).ServiceSpecificCredential
	if got := aws.ToString(reset.ServicePassword); got == "" || got == aws.ToString(first.ServicePassword) {
		t.Error("want a new password from a reset")
	}

	_, err := create(codecommit)
	refused.add(t, "third_for_a_service", err)
	_, err = create(aws.String("s3.amazonaws.com"))
	refused.add(t, "unsupported_service", err)
	golden.New(t).Assert(t.Name()+"_refused", refused)

	iamOK[*iam.UpdateServiceSpecificCredentialOutput](t)(client.UpdateServiceSpecificCredential(ctx, &iam.UpdateServiceSpecificCredentialInput{
		UserName: user, ServiceSpecificCredentialId: first.ServiceSpecificCredentialId, Status: types.StatusTypeInactive,
	}))

	inactive := 0

	for _, c := range list(ofUser) {
		if c.Status == types.StatusTypeInactive {
			inactive++

			if aws.ToString(c.ServiceSpecificCredentialId) != aws.ToString(first.ServiceSpecificCredentialId) {
				t.Errorf("turned off %s", aws.ToString(c.ServiceSpecificCredentialId))
			}
		}
	}

	if inactive != 1 {
		t.Errorf("%d inactive credentials, want 1", inactive)
	}

	if got := list(&iam.ListServiceSpecificCredentialsInput{UserName: user, ServiceName: keyspaces}); len(got) != 1 {
		t.Errorf("listed %d Keyspaces credentials, want 1", len(got))
	}

	// Other tests leave no credentials behind.
	if got := list(&iam.ListServiceSpecificCredentialsInput{AllUsers: aws.Bool(true)}); len(got) != 3 {
		t.Errorf("listed %d credentials of all users, want 3", len(got))
	}

	iamOK[*iam.DeleteServiceSpecificCredentialOutput](t)(client.DeleteServiceSpecificCredential(ctx, &iam.DeleteServiceSpecificCredentialInput{
		UserName: user, ServiceSpecificCredentialId: second.ServiceSpecificCredentialId,
	}))

	if got := list(ofUser); len(got) != 2 {
		t.Errorf("listed %d credentials after deleting one, want 2", len(got))
	}
}

// TestIAM_VirtualMFADevice takes a virtual device from creation to deletion,
// through a rename of the user holding it.
func TestIAM_VirtualMFADevice(t *testing.T) {
	client := newIAMClient(t)
	ctx := t.Context()
	user, renamed := aws.String("iam-mfa-user"), aws.String("iam-mfa-renamed")
	name, path := aws.String("iam-mfa-device"), aws.String("/iam-mfa/")
	refused := iamRefusals{}

	createIAMCredentialUser(t, client, *user)
	t.Cleanup(func() {
		removeIAMCredentials(client, *renamed)
		deleteIAMUserCompletely(client, *renamed)
	})

	input := &iam.CreateVirtualMFADeviceInput{
		VirtualMFADeviceName: name, Path: path, Tags: []types.Tag{{Key: aws.String("team"), Value: aws.String("iam")}},
	}
	device := iamOK[*iam.CreateVirtualMFADeviceOutput](t)(client.CreateVirtualMFADevice(ctx, input)).VirtualMFADevice
	serial := device.SerialNumber

	t.Cleanup(func() {
		bg := context.Background()
		_, _ = client.DeleteVirtualMFADevice(bg, &iam.DeleteVirtualMFADeviceInput{SerialNumber: serial})
	})

	if got, want := aws.ToString(serial), ":mfa/iam-mfa/iam-mfa-device"; !strings.HasSuffix(got, want) {
		t.Errorf("SerialNumber = %q, want an ARN ending in %q", got, want)
	}

	if len(device.Base32StringSeed) == 0 {
		t.Error("no seed to set an authenticator up with")
	}

	// listed returns the device as ListVirtualMFADevices reports it, nil when
	// the assignment filter leaves it out.
	listed := func(status types.AssignmentStatusType) *types.VirtualMFADevice {
		out := iamOK[*iam.ListVirtualMFADevicesOutput](t)(client.ListVirtualMFADevices(ctx, &iam.ListVirtualMFADevicesInput{AssignmentStatus: status}))
		for _, d := range out.VirtualMFADevices {
			if aws.ToString(d.SerialNumber) == aws.ToString(serial) {
				return &d
			}
		}

		return nil
	}
	enable := func(code string) error {
		_, err := client.EnableMFADevice(ctx, &iam.EnableMFADeviceInput{
			UserName: user, SerialNumber: serial, AuthenticationCode1: aws.String(code), AuthenticationCode2: aws.String("654321"),
		})

		return err
	}

	if listed(types.AssignmentStatusTypeUnassigned) == nil || listed(types.AssignmentStatusTypeAssigned) != nil {
		t.Error("a new device is not listed as unassigned only")
	}

	_, err := client.CreateVirtualMFADevice(ctx, input)
	refused.add(t, "same_name", err)
	refused.add(t, "code_too_short", enable("123"))

	if err := enable("123456"); err != nil {
		t.Fatal(err)
	}

	refused.add(t, "already_assigned", enable("123456"))

	_, err = client.DeleteVirtualMFADevice(ctx, &iam.DeleteVirtualMFADeviceInput{SerialNumber: serial})
	refused.add(t, "delete_assigned", err)

	iamOK[*iam.UpdateUserOutput](t)(client.UpdateUser(ctx, &iam.UpdateUserInput{UserName: user, NewUserName: renamed}))

	assigned := listed(types.AssignmentStatusTypeAssigned)
	if assigned == nil || assigned.User == nil || aws.ToString(assigned.User.UserName) != *renamed || assigned.EnableDate == nil {
		t.Fatalf("assigned device = %+v, want one held by %s", assigned, *renamed)
	}

	held := iamOK[*iam.ListMFADevicesOutput](t)(client.ListMFADevices(ctx, &iam.ListMFADevicesInput{UserName: renamed})).MFADevices
	if len(held) != 1 || aws.ToString(held[0].SerialNumber) != aws.ToString(serial) || aws.ToString(held[0].UserName) != *renamed {
		t.Errorf("devices of the renamed user = %+v", held)
	}

	iamOK[*iam.TagMFADeviceOutput](t)(client.TagMFADevice(ctx, &iam.TagMFADeviceInput{
		SerialNumber: serial, Tags: []types.Tag{{Key: aws.String("env"), Value: aws.String("test")}},
	}))
	iamOK[*iam.UntagMFADeviceOutput](t)(client.UntagMFADevice(ctx, &iam.UntagMFADeviceInput{SerialNumber: serial, TagKeys: []string{"team"}}))

	tags := iamOK[*iam.ListMFADeviceTagsOutput](t)(client.ListMFADeviceTags(ctx, &iam.ListMFADeviceTagsInput{SerialNumber: serial}))
	golden.New(t, iamIgnore).Assert(t.Name()+"_tags", tags)

	deactivate := &iam.DeactivateMFADeviceInput{UserName: renamed, SerialNumber: serial}
	iamOK[*iam.DeactivateMFADeviceOutput](t)(client.DeactivateMFADevice(ctx, deactivate))

	_, err = client.DeactivateMFADevice(ctx, deactivate)
	refused.add(t, "deactivate_unassigned", err)

	iamOK[*iam.DeleteVirtualMFADeviceOutput](t)(client.DeleteVirtualMFADevice(ctx, &iam.DeleteVirtualMFADeviceInput{SerialNumber: serial}))

	if listed(types.AssignmentStatusTypeAny) != nil {
		t.Error("a deleted device is still listed")
	}

	golden.New(t).Assert(t.Name()+"_refused", refused)
}

// TestIAM_ForceDestroyUser deletes a user the way Terraform does with
// force_destroy: each kind of credential blocks the deletion until it is listed
// and removed.
func TestIAM_ForceDestroyUser(t *testing.T) {
	client := newIAMClient(t)
	ctx := t.Context()
	user := aws.String("iam-force-destroy-user")
	serial := aws.String("iam-force-destroy-token")

	createIAMCredentialUser(t, client, *user)

	iamOK[*iam.UploadSSHPublicKeyOutput](t)(client.UploadSSHPublicKey(ctx, &iam.UploadSSHPublicKeyInput{
		UserName: user, SSHPublicKeyBody: aws.String(newIAMSSHKey(t, 2048).ssh),
	}))
	iamOK[*iam.UploadSigningCertificateOutput](t)(client.UploadSigningCertificate(ctx, &iam.UploadSigningCertificateInput{
		UserName: user, CertificateBody: aws.String(newIAMCertificate(t)),
	}))
	iamOK[*iam.CreateServiceSpecificCredentialOutput](t)(client.CreateServiceSpecificCredential(ctx, &iam.CreateServiceSpecificCredentialInput{
		UserName: user, ServiceName: aws.String("codecommit.amazonaws.com"),
	}))
	// A serial number that is not an ARN is that of a hardware device.
	iamOK[*iam.EnableMFADeviceOutput](t)(client.EnableMFADevice(ctx, &iam.EnableMFADeviceInput{
		UserName: user, SerialNumber: serial, AuthenticationCode1: aws.String("123456"), AuthenticationCode2: aws.String("654321"),
	}))

	refused := iamRefusals{}
	blocked := func(by string) {
		_, err := client.DeleteUser(ctx, &iam.DeleteUserInput{UserName: user})
		refused.add(t, by, err)
	}

	blocked("ssh_key")

	for _, k := range iamOK[*iam.ListSSHPublicKeysOutput](t)(client.ListSSHPublicKeys(ctx, &iam.ListSSHPublicKeysInput{UserName: user})).SSHPublicKeys {
		iamOK[*iam.DeleteSSHPublicKeyOutput](t)(client.DeleteSSHPublicKey(ctx, &iam.DeleteSSHPublicKeyInput{
			UserName: user, SSHPublicKeyId: k.SSHPublicKeyId,
		}))
	}

	blocked("signing_certificate")

	for _, c := range iamOK[*iam.ListSigningCertificatesOutput](t)(client.ListSigningCertificates(ctx, &iam.ListSigningCertificatesInput{UserName: user})).Certificates {
		iamOK[*iam.DeleteSigningCertificateOutput](t)(client.DeleteSigningCertificate(ctx, &iam.DeleteSigningCertificateInput{
			UserName: user, CertificateId: c.CertificateId,
		}))
	}

	blocked("service_credential")

	for _, c := range iamOK[*iam.ListServiceSpecificCredentialsOutput](t)(client.ListServiceSpecificCredentials(ctx, &iam.ListServiceSpecificCredentialsInput{UserName: user})).ServiceSpecificCredentials {
		iamOK[*iam.DeleteServiceSpecificCredentialOutput](t)(client.DeleteServiceSpecificCredential(ctx, &iam.DeleteServiceSpecificCredentialInput{
			UserName: user, ServiceSpecificCredentialId: c.ServiceSpecificCredentialId,
		}))
	}

	blocked("mfa_device")

	for _, d := range iamOK[*iam.ListMFADevicesOutput](t)(client.ListMFADevices(ctx, &iam.ListMFADevicesInput{UserName: user})).MFADevices {
		iamOK[*iam.DeactivateMFADeviceOutput](t)(client.DeactivateMFADevice(ctx, &iam.DeactivateMFADeviceInput{
			UserName: user, SerialNumber: d.SerialNumber,
		}))
	}

	golden.New(t).Assert(t.Name()+"_refused", refused)
	iamOK[*iam.DeleteUserOutput](t)(client.DeleteUser(ctx, &iam.DeleteUserInput{UserName: user}))
}
