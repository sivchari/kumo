package route53

import (
	"net/http"
	"strings"
	"testing"
)

// kumo has no reusable delegation sets. Creating the zone anyway would answer
// without the set, and Terraform would then replace the zone on every apply.
func TestCreateHostedZone_DelegationSet(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		id       string
		wantCode string
	}{
		"unknown":  {id: "N1PA6795SAMPLE", wantCode: "NoSuchDelegationSet"},
		"too long": {id: strings.Repeat("N", 33), wantCode: "InvalidInput"},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			svc := New(NewMemoryStorage())

			rec := createZone(t, svc, "set.example", "<DelegationSetId>"+tt.id+"</DelegationSetId>")
			if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "<Code>"+tt.wantCode+"</Code>") {
				t.Errorf("CreateHostedZone = %d %s, want %s", rec.Code, rec.Body, tt.wantCode)
			}

			if list := vpcCall(t, svc.ListHostedZones, "", "/", "").Body.String(); strings.Contains(list, "set.example.") {
				t.Errorf("the refused zone was created: %s", list)
			}
		})
	}
}
