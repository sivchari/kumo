package route53

import (
	"net/http"
	"strings"
	"testing"
)

// The limit of a comment counts characters, and the AWS CLI without --comment
// and boto3 without Comment delete it by sending no body.
func TestUpdateHostedZoneComment(t *testing.T) {
	t.Parallel()

	svc := New(NewMemoryStorage())
	id := mustCreateZone(t, svc, "comment.example", "")
	longest := "<Comment>" + strings.Repeat("é", 256) + "</Comment>"

	rec := vpcCall(t, svc.UpdateHostedZoneComment, id, "/",
		"<UpdateHostedZoneCommentRequest>"+longest+"</UpdateHostedZoneCommentRequest>")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), longest) {
		t.Fatalf("256 characters: response = %d %s", rec.Code, rec.Body)
	}

	rec = vpcCall(t, svc.UpdateHostedZoneComment, id, "/", "")
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "<Comment>") {
		t.Errorf("no body: response = %d %s", rec.Code, rec.Body)
	}
}
