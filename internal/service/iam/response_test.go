package iam

import (
	"encoding/xml"
	"testing"
)

// TestService_ResponseEnvelope reads what SDKs other than the Go one rely on:
// the root element and its namespace, and one request ID in header and body.
func TestService_ResponseEnvelope(t *testing.T) {
	t.Parallel()

	s := NewMemoryStorage()
	s.accountID = "000000000000"
	svc := New(s)

	// The requests run in this order: the listing needs the role.
	for _, tt := range []struct {
		root    string
		request []string
	}{
		{"CreateRoleResponse", []string{createRole, "RoleName=envelope", testTrust}},
		{"ListInstanceProfilesForRoleResponse", []string{"Action=ListInstanceProfilesForRole", "RoleName=envelope"}},
		{"ErrorResponse", []string{"Action=GetRole", "RoleName=missing"}},
	} {
		root := tt.root
		w := callQuery(t, svc, tt.request...)

		var body struct {
			XMLName   xml.Name
			RequestID string `xml:"ResponseMetadata>RequestId"`
		}

		if err := xml.Unmarshal(w.Body.Bytes(), &body); err != nil {
			t.Fatalf("%s: %v", root, err)
		}

		if want := (xml.Name{Space: "https://iam.amazonaws.com/doc/2010-05-08/", Local: root}); body.XMLName != want {
			t.Errorf("root = %v, want %v", body.XMLName, want)
		}

		if header := w.Header().Get("X-Amzn-Requestid"); body.RequestID == "" || header != body.RequestID {
			t.Errorf("%s: request ID %q in the header, %q in the body", root, header, body.RequestID)
		}
	}
}
