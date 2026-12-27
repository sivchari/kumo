package acm

import (
	"errors"
	"slices"
	"testing"
)

// importInput returns an import over the certificate of arn, or of a new
// certificate when arn is empty.
func importInput(arn string, tags ...Tag) *ImportCertificateInput {
	return &ImportCertificateInput{
		CertificateArn: arn,
		Certificate:    []byte("cert"),
		PrivateKey:     []byte("key"),
		Tags:           tags,
	}
}

func assertErrorCode(t *testing.T, err error, code string) {
	t.Helper()

	var refused *Error
	if !errors.As(err, &refused) || refused.Code != code {
		t.Errorf("err = %v, want %s", err, code)
	}
}

// importTagged imports a certificate with one tag, and returns its ARN.
func importTagged(t *testing.T, store *MemoryStorage) string {
	t.Helper()

	cert, err := store.ImportCertificate(t.Context(), importInput("", Tag{Key: "env"}))
	if err != nil {
		t.Fatalf("ImportCertificate: %v", err)
	}

	return cert.CertificateArn
}

func assertTagKeys(t *testing.T, store *MemoryStorage, arn string, want ...string) {
	t.Helper()

	tags, err := store.ListTagsForCertificate(t.Context(), arn)
	if err != nil {
		t.Fatalf("ListTagsForCertificate: %v", err)
	}

	keys := make([]string, 0, len(tags))
	for _, tag := range tags {
		keys = append(keys, tag.Key)
	}

	if !slices.Equal(keys, want) {
		t.Errorf("tag keys = %q, want %q", keys, want)
	}
}

func TestImportCertificate_ReimportKeepsTagsAndInUseBy(t *testing.T) {
	t.Parallel()

	store := NewMemoryStorage()
	arn := importTagged(t, store)

	// Nothing in kumo associates a certificate yet.
	users := []string{"arn:aws:elasticloadbalancing:us-east-1:000000000000:loadbalancer/app/web/1"}
	store.Certificates[arn].InUseBy = users

	again, err := store.ImportCertificate(t.Context(), importInput(arn))
	if err != nil {
		t.Fatalf("re-import: %v", err)
	}

	if !slices.Equal(again.InUseBy, users) {
		t.Errorf("InUseBy = %q, want %q", again.InUseBy, users)
	}

	assertTagKeys(t, store, arn, "env")
}

func TestImportCertificate_ReimportRefusesTags(t *testing.T) {
	t.Parallel()

	store := NewMemoryStorage()
	arn := importTagged(t, store)
	before := *store.Certificates[arn].ImportedAt

	_, err := store.ImportCertificate(t.Context(), importInput(arn, Tag{Key: "team"}))
	assertErrorCode(t, err, errInvalidParameter)
	assertTagKeys(t, store, arn, "env")

	if after := *store.Certificates[arn].ImportedAt; !after.Equal(before) {
		t.Errorf("ImportedAt = %v after a refused re-import, want %v", after, before)
	}
}

func TestImportCertificate_OverRequestedCertificate(t *testing.T) {
	t.Parallel()

	store := NewMemoryStorage()

	requested, err := store.RequestCertificate(t.Context(), &RequestCertificateInput{DomainName: "requested.example.com"})
	if err != nil {
		t.Fatalf("RequestCertificate: %v", err)
	}

	_, err = store.ImportCertificate(t.Context(), importInput(requested.CertificateArn))
	assertErrorCode(t, err, errInvalidParameter)

	got := store.Certificates[requested.CertificateArn]
	if got.Type != certificateTypeAmazonIssued || got.DomainName != requested.DomainName {
		t.Errorf("certificate after a refused import = %s %s, want it unchanged", got.Type, got.DomainName)
	}
}

func TestImportCertificate_UnknownARN(t *testing.T) {
	t.Parallel()

	store := NewMemoryStorage()

	_, err := store.ImportCertificate(t.Context(), importInput("arn:aws:acm:us-east-1:000000000000:certificate/missing"))
	assertErrorCode(t, err, errNotFound)

	if len(store.Certificates) != 0 {
		t.Errorf("%d certificates after a refused import, want none", len(store.Certificates))
	}
}
