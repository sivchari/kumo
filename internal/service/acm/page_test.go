package acm

import (
	"errors"
	"slices"
	"testing"
)

// importCertificate imports a certificate, over the one of arn unless that is
// empty.
func importCertificate(t *testing.T, store *MemoryStorage, arn string) *Certificate {
	t.Helper()

	cert, err := store.ImportCertificate(t.Context(), &ImportCertificateInput{
		CertificateArn: arn,
		Certificate:    []byte("cert"),
		PrivateKey:     []byte("key"),
	})
	if err != nil {
		t.Fatalf("ImportCertificate: %v", err)
	}

	return cert
}

// certificateARNs returns the ARNs of a page and the next token.
func certificateARNs(t *testing.T, store *MemoryStorage, statuses []string, size int32, token string) ([]string, string) {
	t.Helper()

	certs, next, err := store.ListCertificates(t.Context(), statuses, size, token)
	if err != nil {
		t.Fatalf("ListCertificates: %v", err)
	}

	arns := make([]string, 0, len(certs))
	for _, cert := range certs {
		arns = append(arns, cert.CertificateArn)
	}

	return arns, next
}

func TestImportCertificate_ReimportKeepsItsPlace(t *testing.T) {
	t.Parallel()

	store := NewMemoryStorage()
	oldest := importCertificate(t, store, "")
	middle := importCertificate(t, store, "")
	newest := importCertificate(t, store, "")

	first, token := certificateARNs(t, store, nil, 1, "")

	again := importCertificate(t, store, oldest.CertificateArn)
	if !again.CreatedAt.Equal(oldest.CreatedAt) {
		t.Errorf("CreatedAt after a re-import = %v, want %v", again.CreatedAt, oldest.CreatedAt)
	}

	rest, _ := certificateARNs(t, store, nil, 2, token)

	want := []string{newest.CertificateArn, middle.CertificateArn, oldest.CertificateArn}
	if got := slices.Concat(first, rest); !slices.Equal(got, want) {
		t.Errorf("walk across a re-import = %q, want %q", got, want)
	}
}

func TestListCertificates_TokenIsOfItsStatuses(t *testing.T) {
	t.Parallel()

	store := NewMemoryStorage()
	importCertificate(t, store, "")
	importCertificate(t, store, "")

	_, token := certificateARNs(t, store, []string{statusIssued, statusPendingValidation}, 1, "")

	// The order and repetition of the statuses do not change the list.
	certificateARNs(t, store, []string{statusPendingValidation, statusIssued, statusIssued}, 1, token)

	for _, statuses := range [][]string{nil, {statusIssued}} {
		_, _, err := store.ListCertificates(t.Context(), statuses, 1, token)

		var refused *Error
		if !errors.As(err, &refused) || refused.Code != errInvalidArgs {
			t.Errorf("ListCertificates(%q) with the token of another filter: err = %v, want %s", statuses, err, errInvalidArgs)
		}
	}
}
