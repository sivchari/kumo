package acm

import (
	"crypto"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// opGetCertificate is the GetCertificate operation name.
const opGetCertificate = "GetCertificate"

// dispatch sends an ACM request with body to svc and returns the response.
func dispatch(t *testing.T, svc *Service, operation, body string) *httptest.ResponseRecorder {
	t.Helper()

	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", strings.NewReader(body))
	req.Header.Set("X-Amz-Target", "CertificateManager."+operation)
	req.Header.Set("Content-Type", "application/x-amz-json-1.1")

	w := httptest.NewRecorder()
	svc.DispatchAction(w, req)

	return w
}

func parsePEMCertificate(t *testing.T, data string) *x509.Certificate {
	t.Helper()

	block, _ := pem.Decode([]byte(data))
	if block == nil {
		t.Fatalf("no PEM block in %q", data)
	}

	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		t.Fatalf("parse certificate: %v", err)
	}

	return cert
}

// keyCounter replaces store.newKey with one that counts the keys generated
// and records whether any was generated while the storage lock was held.
type keyCounter struct {
	mu       sync.Mutex
	keys     int
	lockHeld bool
}

func countKeys(store *MemoryStorage) *keyCounter {
	c := &keyCounter{}

	store.newKey = func(keyAlgorithm string) (crypto.Signer, error) {
		c.mu.Lock()
		defer c.mu.Unlock()

		c.keys++

		if store.mu.TryLock() {
			store.mu.Unlock()
		} else {
			c.lockHeld = true
		}

		return generateKey(keyAlgorithm)
	}

	return c
}

// TestGetCertificate_GeneratesMaterialOnce checks that a request generates no
// key, so it answers at once, and that the first GetCertificate generates it
// without holding the storage lock and stores it for later calls.
func TestGetCertificate_GeneratesMaterialOnce(t *testing.T) {
	t.Parallel()

	store := NewMemoryStorage()
	counter := countKeys(store)
	ctx := t.Context()

	requested, err := store.RequestCertificate(ctx, &RequestCertificateInput{DomainName: "lazy.example.com"})
	if err != nil {
		t.Fatalf("RequestCertificate: %v", err)
	}

	if counter.keys != 0 {
		t.Errorf("RequestCertificate generated %d keys, want none", counter.keys)
	}

	first, err := store.GetCertificate(ctx, requested.CertificateArn)
	if err != nil {
		t.Fatalf("GetCertificate: %v", err)
	}

	second, err := store.GetCertificate(ctx, requested.CertificateArn)
	if err != nil {
		t.Fatalf("GetCertificate: %v", err)
	}

	if counter.lockHeld {
		t.Error("GetCertificate generated the key while holding the storage lock")
	}

	if counter.keys != 1 || second.PrivateKey != first.PrivateKey {
		t.Errorf("two GetCertificate calls generated %d keys, want 1", counter.keys)
	}
}

// TestGetCertificate_ConcurrentFirstCalls runs the first GetCertificate of a
// certificate from several goroutines: every call returns the material that
// was stored, whichever call generated it.
func TestGetCertificate_ConcurrentFirstCalls(t *testing.T) {
	t.Parallel()

	store := NewMemoryStorage()
	ctx := t.Context()

	requested, err := store.RequestCertificate(ctx, &RequestCertificateInput{
		DomainName:   "concurrent-get.example.com",
		KeyAlgorithm: keyAlgorithmECPrime256v1,
	})
	if err != nil {
		t.Fatalf("RequestCertificate: %v", err)
	}

	bodies := make([]string, 8)

	var wg sync.WaitGroup

	for i := range bodies {
		wg.Go(func() {
			got, err := store.GetCertificate(ctx, requested.CertificateArn)
			if err != nil {
				t.Errorf("GetCertificate: %v", err)

				return
			}

			bodies[i] = got.CertificateBody
		})
	}

	wg.Wait()

	stored := store.Certificates[requested.CertificateArn].CertificateBody
	for i, body := range bodies {
		if body != stored {
			t.Errorf("call %d returned material other than the stored one", i)
		}
	}
}

// TestCertificates_ConcurrentAccess runs requests and reads side by side so
// that go test -race reports any write to a certificate after it is stored.
func TestCertificates_ConcurrentAccess(t *testing.T) {
	t.Parallel()

	svc := New(NewMemoryStorage())

	var wg sync.WaitGroup

	for i := range 8 {
		wg.Go(func() {
			w := dispatch(t, svc, "RequestCertificate", fmt.Sprintf(`{"DomainName":"concurrent-%d.example.com","KeyAlgorithm":"EC_prime256v1"}`, i))
			if w.Code != http.StatusOK {
				t.Errorf("RequestCertificate: status %d body=%s", w.Code, w.Body.String())

				return
			}

			var requested RequestCertificateOutput
			if err := json.Unmarshal(w.Body.Bytes(), &requested); err != nil {
				t.Errorf("unmarshal RequestCertificate: %v", err)

				return
			}

			body := `{"CertificateArn":"` + requested.CertificateArn + `"}`
			for _, operation := range []string{opGetCertificate, "DescribeCertificate", "ListCertificates", opGetCertificate} {
				if w := dispatch(t, svc, operation, body); w.Code != http.StatusOK {
					t.Errorf("%s: status %d body=%s", operation, w.Code, w.Body.String())
				}
			}
		})
	}

	wg.Wait()
}
