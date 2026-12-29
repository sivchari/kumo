package route53

import (
	"encoding/xml"
	"net/http"
	"strings"
	"testing"
)

// The AWS CLI without --comment and boto3 without Comment delete the comment by
// sending no body, which the Go SDK of the integration tests cannot send.
func TestUpdateHostedZoneComment_NoBody(t *testing.T) {
	t.Parallel()

	svc := New(NewMemoryStorage())
	h := muxRouter{http.NewServeMux()}
	svc.RegisterRoutes(h)

	var created CreateHostedZoneResponse

	body := serve(t, h, http.StatusCreated, http.MethodPost, "/2013-04-01/hostedzone",
		createZoneBody("comment.example", `<HostedZoneConfig><Comment>old</Comment></HostedZoneConfig>`))
	if err := xml.Unmarshal([]byte(body), &created); err != nil {
		t.Fatal(err)
	}

	path := "/2013-04-01" + created.HostedZone.ID
	updated := serve(t, h, http.StatusOK, http.MethodPost, path, "")
	got := serve(t, h, http.StatusOK, http.MethodGet, path, "")

	if strings.Contains(updated+got, "<Comment>") {
		t.Errorf("comment is left:\n%s\n%s", updated, got)
	}
}
