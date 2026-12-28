package route53

import (
	"encoding/xml"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

const (
	vpcA = `<VPC><VPCRegion>us-east-1</VPCRegion><VPCId>vpc-a</VPCId></VPC>`
	vpcB = `<VPC><VPCRegion>us-east-1</VPCRegion><VPCId>vpc-b</VPCId></VPC>`

	codeNoSuchZone = "NoSuchHostedZone"
	codeConflict   = "ConflictingDomainExists"
	invalidInput   = "InvalidInput"
)

// vpcCall sends a request to the handler of a hosted zone, whose ID is empty
// for the handlers that name none.
func vpcCall(t *testing.T, handler http.HandlerFunc, id, target, body string) *httptest.ResponseRecorder {
	t.Helper()

	method := http.MethodPost
	if body == "" {
		method = http.MethodGet
	}

	req := httptest.NewRequestWithContext(t.Context(), method, target, strings.NewReader(body))
	req.SetPathValue("id", id)

	rec := httptest.NewRecorder()
	handler(rec, req)

	return rec
}

// createZone sends CreateHostedZone with the extra elements.
func createZone(t *testing.T, svc *Service, name, extra string) *httptest.ResponseRecorder {
	t.Helper()

	return vpcCall(t, svc.CreateHostedZone, "", "/", `<CreateHostedZoneRequest><Name>`+name+
		`</Name><CallerReference>r</CallerReference>`+extra+`</CreateHostedZoneRequest>`)
}

// mustCreateZone returns the bare ID of a new zone.
func mustCreateZone(t *testing.T, svc *Service, name, extra string) string {
	t.Helper()

	rec := createZone(t, svc, name, extra)

	var resp CreateHostedZoneResponse
	if err := xml.Unmarshal(rec.Body.Bytes(), &resp); err != nil || rec.Code != http.StatusCreated {
		t.Fatalf("response = %d %s (%v)", rec.Code, rec.Body, err)
	}

	return strings.TrimPrefix(resp.HostedZone.ID, "/hostedzone/")
}

// associate and disassociate send the request for the VPC element.
func associate(t *testing.T, svc *Service, id, vpc string) *httptest.ResponseRecorder {
	t.Helper()

	return vpcCall(t, svc.AssociateVPCWithHostedZone, id, "/",
		`<AssociateVPCWithHostedZoneRequest>`+vpc+`</AssociateVPCWithHostedZoneRequest>`)
}

func disassociate(t *testing.T, svc *Service, id, vpc string) *httptest.ResponseRecorder {
	t.Helper()

	return vpcCall(t, svc.DisassociateVPCFromHostedZone, id, "/",
		`<DisassociateVPCFromHostedZoneRequest>`+vpc+`</DisassociateVPCFromHostedZoneRequest>`)
}

// zoneVPCs returns the VPC IDs GetHostedZone lists, and whether it reports a
// delegation set.
func zoneVPCs(t *testing.T, svc *Service, id string) ([]string, bool) {
	t.Helper()

	rec := vpcCall(t, svc.GetHostedZone, id, "/", "")

	var resp GetHostedZoneResponse
	if err := xml.Unmarshal(rec.Body.Bytes(), &resp); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("response = %d %s (%v)", rec.Code, rec.Body, err)
	}

	var ids []string

	if resp.VPCs != nil {
		for _, vpc := range resp.VPCs.VPC {
			ids = append(ids, vpc.VPCID)
		}
	} else if strings.Contains(rec.Body.String(), "VPCs") {
		t.Errorf("an empty VPCs element: %s", rec.Body)
	}

	return ids, resp.DelegationSet != nil
}

// wantRefusal checks the status and code of an error response.
func wantRefusal(t *testing.T, rec *httptest.ResponseRecorder, status int, code string) {
	t.Helper()

	var resp ErrorResponse
	if err := xml.Unmarshal(rec.Body.Bytes(), &resp); err != nil || rec.Code != status || resp.Error.Code != code {
		t.Errorf("response = %d %s, want %d %s", rec.Code, rec.Body, status, code)
	}
}

func TestHostedZoneVPCs_Lifecycle(t *testing.T) {
	t.Parallel()

	svc := New(NewMemoryStorage())
	id := mustCreateZone(t, svc, "private.example", vpcA)

	if ids, delegated := zoneVPCs(t, svc, id); !slices.Equal(ids, []string{"vpc-a"}) || delegated {
		t.Errorf("private zone: VPCs %v, delegation set %t", ids, delegated)
	}

	// Associating again adds nothing.
	for range 2 {
		if rec := associate(t, svc, id, vpcB); rec.Code != http.StatusOK {
			t.Fatalf("associate: %d %s", rec.Code, rec.Body)
		}
	}

	if ids, _ := zoneVPCs(t, svc, id); !slices.Equal(ids, []string{"vpc-a", "vpc-b"}) {
		t.Errorf("VPCs after associating = %v", ids)
	}

	if rec := disassociate(t, svc, id, vpcA); rec.Code != http.StatusOK {
		t.Fatalf("disassociate: %d %s", rec.Code, rec.Body)
	}

	wantRefusal(t, disassociate(t, svc, id, vpcB), http.StatusBadRequest, "LastVPCAssociation")
	wantRefusal(t, disassociate(t, svc, id, vpcA), http.StatusNotFound, "VPCAssociationNotFound")

	public := mustCreateZone(t, svc, "public.example", "")
	if ids, delegated := zoneVPCs(t, svc, public); ids != nil || !delegated {
		t.Errorf("public zone: VPCs %v, delegation set %t", ids, delegated)
	}
}

func TestHostedZoneVPCs_Refused(t *testing.T) {
	t.Parallel()

	svc := New(NewMemoryStorage())
	mustCreateZone(t, svc, "same.example", vpcA)
	other := mustCreateZone(t, svc, "same.example", vpcB)
	public := mustCreateZone(t, svc, "public.example", "")
	noRegion := `<VPC><VPCId>vpc-c</VPCId></VPC>`

	wantRefusal(t, createZone(t, svc, "same.example", vpcA), http.StatusBadRequest, codeConflict)
	wantRefusal(t, associate(t, svc, other, vpcA), http.StatusBadRequest, codeConflict)
	wantRefusal(t, associate(t, svc, public, vpcA), http.StatusBadRequest, "PublicZoneVPCAssociation")
	wantRefusal(t, associate(t, svc, "ZMISSING", vpcA), http.StatusNotFound, codeNoSuchZone)
	wantRefusal(t, disassociate(t, svc, "ZMISSING", vpcA), http.StatusNotFound, codeNoSuchZone)
	wantRefusal(t, associate(t, svc, other, noRegion), http.StatusBadRequest, invalidInput)
	wantRefusal(t, createZone(t, svc, "new.example", noRegion), http.StatusBadRequest, invalidInput)
}

func TestListHostedZonesByVPC(t *testing.T) {
	t.Parallel()

	svc := New(NewMemoryStorage())
	ids := []string{
		mustCreateZone(t, svc, "one.example", vpcA),
		mustCreateZone(t, svc, "two.example", vpcA),
	}

	mustCreateZone(t, svc, "three.example", vpcB)
	slices.Sort(ids)

	list := func(query string) (ListHostedZonesByVPCResponse, []string) {
		rec := vpcCall(t, svc.ListHostedZonesByVPC, "", "/2013-04-01/hostedzonesbyvpc?"+query, "")

		var resp ListHostedZonesByVPCResponse
		if err := xml.Unmarshal(rec.Body.Bytes(), &resp); err != nil || rec.Code != http.StatusOK {
			t.Fatalf("response = %d %s (%v)", rec.Code, rec.Body, err)
		}

		listed := make([]string, 0, len(resp.HostedZoneSummaries))

		for _, zone := range resp.HostedZoneSummaries {
			if zone.Owner.OwningAccount == "" {
				t.Errorf("zone %s has no owner", zone.HostedZoneID)
			}

			listed = append(listed, zone.HostedZoneID)
		}

		return resp, listed
	}

	query := "vpcid=vpc-a&vpcregion=us-east-1&maxitems=1"

	first, listed := list(query)
	if !slices.Equal(listed, ids[:1]) || first.NextToken == "" {
		t.Fatalf("first page = %v, token %q, want %v", listed, first.NextToken, ids[:1])
	}

	second, listed := list(query + "&nexttoken=" + first.NextToken)
	if !slices.Equal(listed, ids[1:]) || second.NextToken != "" {
		t.Errorf("second page = %v, token %q, want %v", listed, second.NextToken, ids[1:])
	}

	for query, code := range map[string]string{
		"vpcid=vpc-a":    invalidInput,
		"vpcregion=sa-x": invalidInput,
		"vpcid=vpc-a&vpcregion=us-east-1&nexttoken=nope": "InvalidPaginationToken",
	} {
		rec := vpcCall(t, svc.ListHostedZonesByVPC, "", "/2013-04-01/hostedzonesbyvpc?"+query, "")
		wantRefusal(t, rec, http.StatusBadRequest, code)
	}
}
