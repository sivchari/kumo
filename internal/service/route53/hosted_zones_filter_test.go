package route53

import (
	"encoding/xml"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

// listZones returns the response of ListHostedZones to the query.
func listZones(t *testing.T, svc *Service, query string) *httptest.ResponseRecorder {
	t.Helper()

	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/2013-04-01/hostedzone?"+query, http.NoBody)
	rec := httptest.NewRecorder()
	svc.ListHostedZones(rec, req)

	return rec
}

// zoneNames returns the names of one page and its next marker.
func zoneNames(t *testing.T, rec *httptest.ResponseRecorder) ([]string, string) {
	t.Helper()

	var resp ListHostedZonesResponse
	if err := xml.Unmarshal(rec.Body.Bytes(), &resp); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("response = %d %s (%v)", rec.Code, rec.Body, err)
	}

	names := make([]string, 0, len(resp.HostedZones))
	for _, zone := range resp.HostedZones {
		names = append(names, zone.Name)
	}

	return names, resp.NextMarker
}

// The type filters the zones before they are paged: the IDs put a public zone
// between the two private ones.
func TestListHostedZones_Type(t *testing.T) {
	t.Parallel()

	storage := NewMemoryStorage()

	for _, zone := range []*HostedZone{
		{ID: "/hostedzone/ZT1", Name: "a.example.", Config: HostedZoneConfig{PrivateZone: true}},
		{ID: "/hostedzone/ZT2", Name: "b.example."},
		{ID: "/hostedzone/ZT3", Name: "c.example.", Config: HostedZoneConfig{PrivateZone: true}},
	} {
		if err := storage.CreateHostedZone(zone); err != nil {
			t.Fatal(err)
		}
	}

	svc := New(storage)

	first, marker := zoneNames(t, listZones(t, svc, "hostedzonetype=PrivateHostedZone&maxitems=1"))
	if !slices.Equal(first, []string{"a.example."}) || marker != "ZT3" {
		t.Fatalf("first page = %v, next marker %q", first, marker)
	}

	second, marker := zoneNames(t, listZones(t, svc, "hostedzonetype=PrivateHostedZone&maxitems=1&marker="+marker))
	if !slices.Equal(second, []string{"c.example."}) || marker != "" {
		t.Errorf("second page = %v, next marker %q", second, marker)
	}
}

// Terraform and the CLI create a private zone by naming its VPC, without
// setting PrivateZone.
func TestCreateHostedZone_VPCMakesPrivate(t *testing.T) {
	t.Parallel()

	svc := New(NewMemoryStorage())
	body := `<CreateHostedZoneRequest><Name>vpc.example</Name><CallerReference>r</CallerReference>` +
		`<HostedZoneConfig><Comment>c</Comment></HostedZoneConfig>` +
		`<VPC><VPCRegion>us-east-1</VPCRegion><VPCId>vpc-1</VPCId></VPC></CreateHostedZoneRequest>`

	rec := httptest.NewRecorder()
	svc.CreateHostedZone(rec, httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", strings.NewReader(body)))

	var created CreateHostedZoneResponse
	if err := xml.Unmarshal(rec.Body.Bytes(), &created); err != nil || rec.Code != http.StatusCreated {
		t.Fatalf("response = %d %s (%v)", rec.Code, rec.Body, err)
	}

	if config := created.HostedZone.Config; !config.PrivateZone || config.Comment != "c" {
		t.Errorf("config = %+v, want a private zone with its comment", config)
	}
}

// Data directories of older versions hold UUIDs as zone IDs, so a marker that
// is one has to be taken.
func TestListHostedZones_UUIDMarker(t *testing.T) {
	t.Parallel()

	if rec := listZones(t, New(NewMemoryStorage()), "marker="+legacyID); rec.Code != http.StatusOK {
		t.Errorf("response = %d %s", rec.Code, rec.Body)
	}
}
