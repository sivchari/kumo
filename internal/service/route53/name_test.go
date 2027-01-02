package route53

import (
	"net/http"
	"testing"
)

// Only ASCII letters are folded: every other byte of a name is kept as sent,
// including bytes that are not UTF-8.
func TestNormalizeDNSName_KeepsOtherBytes(t *testing.T) {
	t.Parallel()

	for name, want := range map[string]string{
		"É.Example":    "É.example.",
		"\xff.Example": "\xff.example.",
	} {
		if got := normalizeDNSName(name); got != want {
			t.Errorf("normalizeDNSName(%q) = %q, want %q", name, got, want)
		}
	}
}

// The SDK refuses an empty type before it is sent, other clients do not.
func TestChangeResourceRecordSets_EmptyType(t *testing.T) {
	t.Parallel()

	svc, h := newService(t, t.TempDir())

	zone := &HostedZone{Name: "empty.example."}
	if err := svc.insertHostedZone(zone); err != nil {
		t.Fatal(err)
	}

	serve(t, h, http.StatusBadRequest, http.MethodPost, "/2013-04-01"+zone.ID+"/rrset",
		recordChangeBody("CREATE", "www.empty.example.", "", "192.0.2.1"))
}
