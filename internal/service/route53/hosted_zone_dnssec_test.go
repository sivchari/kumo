package route53

import (
	"encoding/xml"
	"net/http"
	"testing"
)

func TestGetDNSSEC(t *testing.T) {
	t.Parallel()

	svc := New(NewMemoryStorage())
	public := mustCreateZone(t, svc, "public.example", "")
	private := mustCreateZone(t, svc, "private.example", vpcA)

	rec := vpcCall(t, svc.GetDNSSEC, public, "/", "")

	var resp GetDNSSECResponse
	if err := xml.Unmarshal(rec.Body.Bytes(), &resp); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("response = %d %s (%v)", rec.Code, rec.Body, err)
	}

	if resp.Status.ServeSignature != "NOT_SIGNING" {
		t.Errorf("ServeSignature = %q, want NOT_SIGNING", resp.Status.ServeSignature)
	}

	wantRefusal(t, vpcCall(t, svc.GetDNSSEC, private, "/", ""), http.StatusBadRequest, "InvalidArgument")
	wantRefusal(t, vpcCall(t, svc.GetDNSSEC, "ZMISSING", "/", ""), http.StatusNotFound, codeNoSuchZone)
}
