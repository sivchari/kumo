package route53

import (
	"encoding/xml"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// muxRouter adapts http.ServeMux to service.Router so tests exercise the
// registered routes and their path values.
type muxRouter struct{ *http.ServeMux }

func (m muxRouter) Handle(method, pattern string, handler http.HandlerFunc) {
	m.ServeMux.HandleFunc(method+" "+pattern, handler)
}

func (m muxRouter) HandleFunc(method, pattern string, handler http.HandlerFunc) {
	m.Handle(method, pattern, handler)
}

// newService returns a service persisting into dir, and its routes.
func newService(t *testing.T, dir string) (*Service, http.Handler) {
	t.Helper()

	svc := New(NewMemoryStorage(WithDataDir(dir)))
	// Flush synchronously so no debounced save outlives the temp dir.
	t.Cleanup(func() { _ = svc.Close() })

	mux := muxRouter{http.NewServeMux()}
	svc.RegisterRoutes(mux)

	return svc, mux
}

// serve sends the request to h and fails the test unless it answers with want.
func serve(t *testing.T, h http.Handler, want int, method, path, body string) string {
	t.Helper()

	req := httptest.NewRequestWithContext(t.Context(), method, path, strings.NewReader(body))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != want {
		t.Errorf("%s %s = %d, want %d: %s", method, path, rec.Code, want, rec.Body)
	}

	return rec.Body.String()
}

// createZoneBody is a CreateHostedZone request with the extra elements.
func createZoneBody(name, extra string) string {
	return `<CreateHostedZoneRequest><Name>` + name + `</Name><CallerReference>` + name + `</CallerReference>` +
		extra + `</CreateHostedZoneRequest>`
}

// recordChangeBody is a change batch with one change of a record set with one
// value.
func recordChangeBody(action, name, recordType, value string) string {
	return `<ChangeResourceRecordSetsRequest><ChangeBatch><Comment>batch</Comment><Changes><Change><Action>` + action +
		`</Action><ResourceRecordSet><Name>` + name + `</Name><Type>` + recordType + `</Type><TTL>300</TTL>` +
		`<ResourceRecords><ResourceRecord><Value>` + value + `</Value></ResourceRecord></ResourceRecords>` +
		`</ResourceRecordSet></Change></Changes></ChangeBatch></ChangeResourceRecordSetsRequest>`
}

// Everything written to a data directory reads the same after a restart.
func TestRestart(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	svc, h := newService(t, dir)

	const vpcA = `<VPC><VPCRegion>us-east-1</VPCRegion><VPCId>vpc-a</VPCId></VPC>`

	var created CreateHostedZoneResponse

	body := serve(t, h, http.StatusCreated, http.MethodPost, "/2013-04-01/hostedzone",
		createZoneBody("restart.example", `<HostedZoneConfig><Comment>kept</Comment></HostedZoneConfig>`+vpcA))
	if err := xml.Unmarshal([]byte(body), &created); err != nil {
		t.Fatal(err)
	}

	id := strings.TrimPrefix(created.HostedZone.ID, "/hostedzone/")
	zonePath := "/2013-04-01/hostedzone/" + id
	tagsPath := "/2013-04-01/tags/hostedzone/" + id

	serve(t, h, http.StatusOK, http.MethodPost, zonePath+"/associatevpc", `<AssociateVPCWithHostedZoneRequest>`+
		`<VPC><VPCRegion>us-west-2</VPCRegion><VPCId>vpc-b</VPCId></VPC></AssociateVPCWithHostedZoneRequest>`)
	serve(t, h, http.StatusOK, http.MethodPost, tagsPath,
		`<ChangeTagsForResourceRequest><AddTags><Tag><Key>env</Key><Value>test</Value></Tag></AddTags></ChangeTagsForResourceRequest>`)

	var changed ChangeResourceRecordSetsResponse

	body = serve(t, h, http.StatusOK, http.MethodPost, zonePath+"/rrset",
		recordChangeBody("CREATE", "www.restart.example.", "A", "192.0.2.1"))
	if err := xml.Unmarshal([]byte(body), &changed); err != nil {
		t.Fatal(err)
	}

	paths := []string{zonePath, zonePath + "/rrset", tagsPath, "/2013-04-01" + changed.ChangeInfo.ID}
	read := func(h http.Handler) []string {
		bodies := make([]string, 0, len(paths))
		for _, path := range paths {
			bodies = append(bodies, serve(t, h, http.StatusOK, http.MethodGet, path, ""))
		}

		return bodies
	}
	before := read(h)

	if err := svc.Close(); err != nil {
		t.Fatal(err)
	}

	_, restarted := newService(t, dir)
	for i, after := range read(restarted) {
		if after != before[i] {
			t.Errorf("%s after a restart:\n got  %s\n want %s", paths[i], after, before[i])
		}
	}
}

const (
	oldZoneID = "0b20e967-b61f-4b98-bdb0-ea6c9e3e5a6c"
	oldKey    = "/hostedzone/" + oldZoneID
)

// oldSnapshot is a route53.json as earlier versions wrote it: a UUID zone ID,
// names kept as sent, an unlisted record type and no SOA record.
const oldSnapshot = `{
  "hostedZones": {
    "` + oldKey + `": {"ID": "` + oldKey + `", "Name": "old.example.", "CallerReference": "r", "ResourceRecordSetCount": 4}
  },
  "recordSets": {
    "` + oldKey + `": [
      {"Name": "old.example.", "Type": "NS", "TTL": 300, "ResourceRecords": [{"Value": "ns.kept."}]},
      {"Name": "www.old.example", "Type": "A", "TTL": 300, "ResourceRecords": [{"Value": "192.0.2.1"}]},
      {"Name": "WWW.old.example.", "Type": "A", "TTL": 300, "ResourceRecords": [{"Value": "192.0.2.9"}]},
      {"Name": "foo.old.example.", "Type": "FOO", "TTL": 300, "ResourceRecords": [{"Value": "bar"}]}
    ]
  },
  "changes": {},
  "tags": {"hostedzone/` + oldZoneID + `": [{"Key": "env", "Value": "old"}]}
}`

// listOnePerPage reads the zone's record sets one a page, as "name type value".
func listOnePerPage(t *testing.T, h http.Handler, zonePath string) []string {
	t.Helper()

	var listed []string

	query := url.Values{"maxitems": {"1"}}

	for range 10 {
		var page ListResourceRecordSetsResponse

		body := serve(t, h, http.StatusOK, http.MethodGet, zonePath+"/rrset?"+query.Encode(), "")
		if err := xml.Unmarshal([]byte(body), &page); err != nil {
			t.Fatal(err)
		}

		for i := range page.ResourceRecordSets {
			r := &page.ResourceRecordSets[i]
			value := r.ResourceRecords[0].Value
			// The SOA value is made up by kumo.
			if r.Type == "SOA" {
				value = ""
			}

			listed = append(listed, r.Name+" "+r.Type+" "+value)
		}

		if !page.IsTruncated {
			return listed
		}

		query.Set("name", page.NextRecordName)
		query.Set("type", page.NextRecordType)
	}

	t.Fatalf("still truncated after 10 pages: %q", listed)

	return nil
}

func TestLoad_OldDataDirectory(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "route53.json"), []byte(oldSnapshot), 0o600); err != nil {
		t.Fatal(err)
	}

	_, h := newService(t, dir)
	zonePath := "/2013-04-01/hostedzone/" + oldZoneID

	// The NS record of the data is kept and the missing SOA added. Both
	// spellings of www are listed, each once.
	want := []string{
		"old.example. NS ns.kept.",
		"old.example. SOA ",
		"foo.old.example. FOO bar",
		"WWW.old.example. A 192.0.2.9",
		"www.old.example A 192.0.2.1",
	}
	if got := listOnePerPage(t, h, zonePath); !slices.Equal(got, want) {
		t.Fatalf("records:\n got  %q\n want %q", got, want)
	}

	var zone GetHostedZoneResponse
	if err := xml.Unmarshal([]byte(serve(t, h, http.StatusOK, http.MethodGet, zonePath, "")), &zone); err != nil {
		t.Fatal(err)
	}

	if zone.HostedZone.ID != oldKey || zone.HostedZone.ResourceRecordSetCount != 5 {
		t.Errorf("zone = %q with %d records", zone.HostedZone.ID, zone.HostedZone.ResourceRecordSetCount)
	}

	if tags := serve(t, h, http.StatusOK, http.MethodGet, "/2013-04-01/tags/hostedzone/"+oldZoneID, ""); !strings.Contains(tags, "<Value>old</Value>") {
		t.Errorf("tags = %s", tags)
	}

	if zones := serve(t, h, http.StatusOK, http.MethodGet, "/2013-04-01/hostedzone?marker="+oldZoneID, ""); !strings.Contains(zones, oldKey) {
		t.Errorf("zones from the UUID marker = %s", zones)
	}

	change := func(status int, action, name, recordType, value string) {
		serve(t, h, status, http.MethodPost, zonePath+"/rrset", recordChangeBody(action, name, recordType, value))
	}

	// Every spelling is found, and the unlisted type can still be deleted.
	change(http.StatusBadRequest, "CREATE", "www.old.example.", "A", "192.0.2.1")
	change(http.StatusOK, "UPSERT", "www.old.example.", "A", "192.0.2.2")
	change(http.StatusOK, "DELETE", "www.old.example.", "A", "192.0.2.2")
	change(http.StatusOK, "DELETE", "www.old.example.", "A", "192.0.2.9")
	change(http.StatusOK, "DELETE", "foo.old.example.", "FOO", "bar")

	if got := listOnePerPage(t, h, zonePath); !slices.Equal(got, want[:2]) {
		t.Errorf("records left:\n got  %q\n want %q", got, want[:2])
	}
}
