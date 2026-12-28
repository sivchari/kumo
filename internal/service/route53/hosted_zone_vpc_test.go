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

// mustCreateZone returns the bare ID of a new zone with the extra elements.
func mustCreateZone(t *testing.T, svc *Service, name, extra string) string {
	t.Helper()

	rec := vpcCall(t, svc.CreateHostedZone, "", "/", `<CreateHostedZoneRequest><Name>`+name+
		`</Name><CallerReference>r</CallerReference>`+extra+`</CreateHostedZoneRequest>`)

	var resp CreateHostedZoneResponse
	if err := xml.Unmarshal(rec.Body.Bytes(), &resp); err != nil || rec.Code != http.StatusCreated {
		t.Fatalf("response = %d %s (%v)", rec.Code, rec.Body, err)
	}

	return strings.TrimPrefix(resp.HostedZone.ID, "/hostedzone/")
}

func TestListHostedZonesByVPC_Paging(t *testing.T) {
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
}
