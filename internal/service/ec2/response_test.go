package ec2

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

// dispatch runs an action as the Query dispatcher of the server passes it on:
// the parameters in the form and, as JSON, in body.
func dispatch(t *testing.T, svc *Service, w http.ResponseWriter, form url.Values, body string) {
	t.Helper()

	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/?Action="+form.Get("Action"),
		strings.NewReader(body))
	req.Form = form
	svc.DispatchAction(w, req)
}

// untaggable is a storage that creates resources but cannot tag them.
type untaggable struct{ *MemoryStorage }

func (untaggable) CreateTags(context.Context, []string, []Tag) error {
	return &Error{Code: errInvalidParameter, Message: "cannot tag"}
}

// A creation whose tags cannot be applied is not answered as a success.
func TestCreateVpc_TagErrorReturned(t *testing.T) {
	t.Parallel()

	rec := httptest.NewRecorder()
	dispatch(t, New(untaggable{NewMemoryStorage()}), rec, url.Values{
		"Action":                          {"CreateVpc"},
		"TagSpecification.1.ResourceType": {"vpc"},
		"TagSpecification.1.Tag.1.Key":    {"Name"},
	}, `{"CidrBlock":"10.0.0.0/16"}`)

	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "cannot tag") {
		t.Errorf("status %d body %s, want the error of CreateTags", rec.Code, rec.Body)
	}
}
