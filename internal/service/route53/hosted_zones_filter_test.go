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

// The IDs order the zones, so a public zone lies between the private ones.
func zoneService(t *testing.T) *Service {
	t.Helper()

	storage := NewMemoryStorage()

	for _, zone := range []*HostedZone{
		{ID: "/hostedzone/ZT1", Name: "a.example.", Config: &HostedZoneConfig{PrivateZone: true}},
		{ID: "/hostedzone/ZT2", Name: "b.example."},
		{ID: "/hostedzone/ZT3", Name: "c.example.", Config: &HostedZoneConfig{PrivateZone: true}},
		{ID: "/hostedzone/ZT4", Name: "d.example.", Config: &HostedZoneConfig{}},
	} {
		if err := storage.CreateHostedZone(zone); err != nil {
			t.Fatal(err)
		}
	}

	return New(storage)
}

func TestListHostedZones_Type(t *testing.T) {
	t.Parallel()

	svc := zoneService(t)

	first, marker := zoneNames(t, listZones(t, svc, "hostedzonetype=PrivateHostedZone&maxitems=1"))
	if !slices.Equal(first, []string{"a.example."}) || marker != "ZT3" {
		t.Fatalf("first page = %v, next marker %q", first, marker)
	}

	second, marker := zoneNames(t, listZones(t, svc, "hostedzonetype=PrivateHostedZone&maxitems=1&marker="+marker))
	if !slices.Equal(second, []string{"c.example."}) || marker != "" {
		t.Errorf("second page = %v, next marker %q", second, marker)
	}

	if all, _ := zoneNames(t, listZones(t, svc, "hostedzonetype=")); len(all) != 4 {
		t.Errorf("without a type the listing has %v, want every zone", all)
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

	if config := created.HostedZone.Config; config == nil || !config.PrivateZone || config.Comment != "c" {
		t.Errorf("config = %+v, want a private zone with its comment", config)
	}
}

// The Terraform AWS provider takes a private zone's name servers from its NS
// record, and fails without one.
func TestCreateHostedZone_PrivateApexRecords(t *testing.T) {
	t.Parallel()

	storage := NewMemoryStorage()

	for id, private := range map[string]bool{"/hostedzone/ZP": true, "/hostedzone/ZQ": false} {
		zone := &HostedZone{ID: id, Name: "apex.example.", Config: &HostedZoneConfig{PrivateZone: private}}
		if err := storage.CreateHostedZone(zone); err != nil {
			t.Fatal(err)
		}

		records, err := storage.GetRecordSets(id)
		if err != nil {
			t.Fatal(err)
		}

		var got []string
		for i := range records {
			got = append(got, records[i].Name+" "+records[i].Type)
		}

		var want []string
		if private {
			want = []string{"apex.example. NS", "apex.example. SOA"}
		}

		if !slices.Equal(got, want) || zone.ResourceRecordSetCount != int64(len(want)) {
			t.Errorf("private=%t: records %v (count %d), want %v", private, got, zone.ResourceRecordSetCount, want)
		}
	}
}

func TestListHostedZones_Refused(t *testing.T) {
	t.Parallel()

	svc := zoneService(t)

	const invalidInput = "InvalidInput"

	tests := []struct {
		query, code string
	}{
		{"hostedzonetype=PublicHostedZone", invalidInput},
		// kumo has no reusable delegation sets, so no ID names one.
		{"delegationsetid=N1PA6795SAMMPLE", "NoSuchDelegationSet"},
		{"delegationsetid=" + strings.Repeat("N", 33), invalidInput},
	}

	for _, tt := range tests {
		rec := listZones(t, svc, tt.query)

		var resp ErrorResponse
		if err := xml.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatalf("response %q: %v", rec.Body, err)
		}

		if rec.Code != http.StatusBadRequest || resp.Error.Code != tt.code {
			t.Errorf("%s: response = %d %s, want 400 %s", tt.query, rec.Code, rec.Body, tt.code)
		}
	}
}
