package route53

import (
	"net/http"
	"strings"
	"testing"
)

func commentBody(comment string) string {
	return "<UpdateHostedZoneCommentRequest>" + comment + "</UpdateHostedZoneCommentRequest>"
}

func TestUpdateHostedZoneComment(t *testing.T) {
	t.Parallel()

	svc := New(NewMemoryStorage())
	id := mustCreateZone(t, svc, "comment.example",
		"<HostedZoneConfig><Comment>before</Comment><PrivateZone>true</PrivateZone></HostedZoneConfig>")

	// Each step starts from the zone the previous one left.
	steps := []struct {
		name string
		body string
		want string
	}{
		{"replaced", commentBody("<Comment>after</Comment>"), "<Config><Comment>after</Comment><PrivateZone>true</PrivateZone></Config>"},
		{"deleted when omitted", commentBody(""), "<Config><PrivateZone>true</PrivateZone></Config>"},
		{"longest", commentBody("<Comment>" + strings.Repeat("é", 256) + "</Comment>"), strings.Repeat("é", 256)},
		// The AWS CLI without --comment and boto3 without Comment send no body.
		{"deleted without a body", "", "<Config><PrivateZone>true</PrivateZone></Config>"},
	}

	for _, step := range steps {
		rec := vpcCall(t, svc.UpdateHostedZoneComment, id, "/", step.body)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), step.want) {
			t.Fatalf("%s: response = %d %s, want %s", step.name, rec.Code, rec.Body, step.want)
		}

		if got := vpcCall(t, svc.GetHostedZone, id, "/", "").Body.String(); !strings.Contains(got, step.want) {
			t.Errorf("%s: GetHostedZone = %s, want %s", step.name, got, step.want)
		}
	}
}

func TestUpdateHostedZoneComment_Refused(t *testing.T) {
	t.Parallel()

	svc := New(NewMemoryStorage())
	id := mustCreateZone(t, svc, "comment.example", "")

	tests := map[string]struct {
		id       string
		comment  string
		wantCode int
		wantErr  string
	}{
		"too long":     {id, strings.Repeat("c", 257), http.StatusBadRequest, invalidInput},
		"unknown zone": {"ZMISSING", "c", http.StatusNotFound, "NoSuchHostedZone"},
	}

	for name, tt := range tests {
		rec := vpcCall(t, svc.UpdateHostedZoneComment, tt.id, "/", commentBody("<Comment>"+tt.comment+"</Comment>"))
		if rec.Code != tt.wantCode || !strings.Contains(rec.Body.String(), "<Code>"+tt.wantErr+"</Code>") {
			t.Errorf("%s: response = %d %s, want %d %s", name, rec.Code, rec.Body, tt.wantCode, tt.wantErr)
		}
	}
}
