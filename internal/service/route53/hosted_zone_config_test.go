package route53

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

// publicConfig is the Config of a public zone without a comment. The Terraform
// AWS provider's data source panics without the element.
const publicConfig = "<Config><PrivateZone>false</PrivateZone></Config>"

func TestCreateHostedZone_ConfigAlwaysReturned(t *testing.T) {
	t.Parallel()

	svc := New(NewMemoryStorage())

	created := createZone(t, svc, "plain.example", "")
	if !strings.Contains(created.Body.String(), publicConfig) {
		t.Errorf("CreateHostedZone = %s, want %s", created.Body, publicConfig)
	}

	id := mustCreateZone(t, svc, "other.example", "")

	for name, body := range map[string]string{
		"GetHostedZone":   vpcCall(t, svc.GetHostedZone, id, "/", "").Body.String(),
		"ListHostedZones": vpcCall(t, svc.ListHostedZones, "", "/", "").Body.String(),
	} {
		if !strings.Contains(body, publicConfig) {
			t.Errorf("%s = %s, want %s", name, body, publicConfig)
		}
	}
}

// Data directories written before every zone had a Config hold null there, or
// nothing.
func TestLoad_ZoneWithoutConfig(t *testing.T) {
	t.Parallel()

	for name, zone := range map[string]string{
		"null":    `{"ID":"/hostedzone/ZOLD","Name":"old.example.","Config":null}`,
		"missing": `{"ID":"/hostedzone/ZOLD","Name":"old.example."}`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			storage := NewMemoryStorage()
			if err := json.Unmarshal([]byte(`{"hostedZones":{"/hostedzone/ZOLD":`+zone+`}}`), storage); err != nil {
				t.Fatal(err)
			}

			rec := vpcCall(t, New(storage).GetHostedZone, "ZOLD", "/", "")
			if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), publicConfig) {
				t.Errorf("GetHostedZone = %d %s, want %s", rec.Code, rec.Body, publicConfig)
			}
		})
	}
}
