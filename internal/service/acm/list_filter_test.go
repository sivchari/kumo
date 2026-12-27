package acm

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
)

// listPage is what a ListCertificates request is answered with.
type listPage struct {
	status    int
	errType   string
	nextToken string
	domains   []string
}

// listCertificates sends body to the ListCertificates handler.
func listCertificates(t *testing.T, store *MemoryStorage, body string) *listPage {
	t.Helper()

	recorder := httptest.NewRecorder()
	New(store).ListCertificates(recorder, httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", strings.NewReader(body)))

	answer := map[string]any{}
	if err := json.Unmarshal(recorder.Body.Bytes(), &answer); err != nil {
		t.Fatalf("unmarshal %q: %v", recorder.Body.String(), err)
	}

	page := &listPage{status: recorder.Code, domains: []string{}}
	page.errType, _ = answer["__type"].(string)
	page.nextToken, _ = answer["NextToken"].(string)

	summaries, _ := answer["CertificateSummaryList"].([]any)
	for _, summary := range summaries {
		fields, _ := summary.(map[string]any)
		domain, _ := fields["DomainName"].(string)
		page.domains = append(page.domains, domain)
	}

	return page
}

// certificatesOfAlgorithms holds one certificate per algorithm, named after it
// and each a minute newer than the one before.
func certificatesOfAlgorithms(t *testing.T, algorithms ...string) *MemoryStorage {
	t.Helper()

	store := NewMemoryStorage()
	created := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

	for i, algorithm := range algorithms {
		cert := importCertificate(t, store, "")

		stored := store.Certificates[cert.CertificateArn]
		stored.DomainName = algorithm
		stored.KeyAlgorithm = algorithm
		stored.CreatedAt = created.Add(time.Duration(i) * time.Minute)
	}

	return store
}

func TestListCertificates_KeyTypes(t *testing.T) {
	t.Parallel()

	store := certificatesOfAlgorithms(t, keyAlgorithmRSA1024, keyAlgorithmRSA2048, keyAlgorithmRSA4096, keyAlgorithmECPrime256v1)

	tests := []struct {
		name string
		body string
		want []string
	}{
		{"no Includes", `{}`, []string{keyAlgorithmRSA2048, keyAlgorithmRSA1024}},
		{"Includes without keyTypes", `{"Includes":{}}`, []string{keyAlgorithmRSA2048, keyAlgorithmRSA1024}},
		{"one type", `{"Includes":{"keyTypes":["EC_prime256v1"]}}`, []string{keyAlgorithmECPrime256v1}},
		{
			"two types", `{"Includes":{"keyTypes":["RSA_4096","RSA_2048"]}}`,
			[]string{keyAlgorithmRSA4096, keyAlgorithmRSA2048},
		},
		{"a type of no certificate", `{"Includes":{"keyTypes":["EC_secp521r1"]}}`, []string{}},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			page := listCertificates(t, store, test.body)
			if !slices.Equal(page.domains, test.want) {
				t.Errorf("ListCertificates(%s) = %q, want %q", test.body, page.domains, test.want)
			}
		})
	}
}

func TestListCertificates_SortsByCreation(t *testing.T) {
	t.Parallel()

	store := certificatesOfAlgorithms(t, keyAlgorithmRSA1024, keyAlgorithmRSA2048, keyAlgorithmRSA4096)
	all := `"Includes":{"keyTypes":["RSA_1024","RSA_2048","RSA_4096"]},"SortBy":"CREATED_AT"`

	tests := []struct {
		order string
		want  []string
	}{
		{"ASCENDING", []string{keyAlgorithmRSA1024, keyAlgorithmRSA2048, keyAlgorithmRSA4096}},
		{"DESCENDING", []string{keyAlgorithmRSA4096, keyAlgorithmRSA2048, keyAlgorithmRSA1024}},
	}

	for _, test := range tests {
		t.Run(test.order, func(t *testing.T) {
			t.Parallel()

			var got []string

			token := ""

			for {
				page := listCertificates(t, store, `{`+all+`,"SortOrder":"`+test.order+`","MaxItems":2`+token+`}`)
				got = append(got, page.domains...)

				if page.nextToken == "" || len(got) > len(test.want) {
					break
				}

				token = `,"NextToken":"` + page.nextToken + `"`
			}

			if !slices.Equal(got, test.want) {
				t.Errorf("pages in %s order = %q, want %q", test.order, got, test.want)
			}
		})
	}
}

func TestListCertificates_RefusesArguments(t *testing.T) {
	t.Parallel()

	store := certificatesOfAlgorithms(t, keyAlgorithmRSA2048, keyAlgorithmRSA2048)

	ascending := listCertificates(t, store, `{"SortBy":"CREATED_AT","SortOrder":"ASCENDING","MaxItems":1}`).nextToken
	filtered := listCertificates(t, store, `{"Includes":{"keyTypes":["RSA_2048"]},"MaxItems":1}`).nextToken

	tests := []struct {
		name string
		body string
		want string
	}{
		{"SortBy alone", `{"SortBy":"CREATED_AT"}`, errInvalidArgs},
		{"SortOrder alone", `{"SortOrder":"ASCENDING"}`, errInvalidArgs},
		{"unknown SortBy", `{"SortBy":"DOMAIN_NAME","SortOrder":"ASCENDING"}`, errInvalidParameter},
		{"unknown SortOrder", `{"SortBy":"CREATED_AT","SortOrder":"UP"}`, errInvalidParameter},
		{"unknown key type", `{"Includes":{"keyTypes":["RSA-2048"]}}`, errInvalidParameter},
		{"token of another order", `{"NextToken":"` + ascending + `"}`, errInvalidArgs},
		{"token of other key types", `{"NextToken":"` + filtered + `"}`, errInvalidArgs},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			page := listCertificates(t, store, test.body)
			if page.status != http.StatusBadRequest || page.errType != test.want {
				t.Errorf("ListCertificates(%s) = %d %q, want 400 %s", test.body, page.status, page.errType, test.want)
			}
		})
	}
}
