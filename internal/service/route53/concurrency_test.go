package route53

import (
	"encoding/xml"
	"net/http"
	"strings"
	"sync"
	"testing"
)

// What one request reads is not what another is writing. The race detector
// reports it when they share memory.
func TestConcurrentUse(t *testing.T) {
	t.Parallel()

	svc := New(NewMemoryStorage())
	h := muxRouter{http.NewServeMux()}
	svc.RegisterRoutes(h)

	var created CreateHostedZoneResponse

	body := serve(t, h, http.StatusCreated, http.MethodPost, "/2013-04-01/hostedzone", createZoneBody("busy.example", ""))
	if err := xml.Unmarshal([]byte(body), &created); err != nil {
		t.Fatal(err)
	}

	id := strings.TrimPrefix(created.HostedZone.ID, "/hostedzone/")
	zonePath := "/2013-04-01/hostedzone/" + id
	tagsPath := "/2013-04-01/tags/hostedzone/" + id

	var wg sync.WaitGroup

	for _, worker := range []string{"a", "b", "c", "d"} {
		wg.Go(func() {
			for range 25 {
				serve(t, h, http.StatusOK, http.MethodPost, zonePath+"/rrset",
					recordChangeBody("UPSERT", worker+".busy.example.", "A", "192.0.2.1"))
				serve(t, h, http.StatusOK, http.MethodPost, zonePath,
					`<UpdateHostedZoneCommentRequest><Comment>`+worker+`</Comment></UpdateHostedZoneCommentRequest>`)
				serve(t, h, http.StatusOK, http.MethodPost, tagsPath, `<ChangeTagsForResourceRequest><AddTags><Tag><Key>env</Key>`+
					`<Value>`+worker+`</Value></Tag></AddTags></ChangeTagsForResourceRequest>`)

				for _, path := range []string{zonePath, zonePath + "/rrset", tagsPath, "/2013-04-01/hostedzone"} {
					serve(t, h, http.StatusOK, http.MethodGet, path, "")
				}
			}
		})
	}

	wg.Wait()

	var listed ListResourceRecordSetsResponse
	if err := xml.Unmarshal([]byte(serve(t, h, http.StatusOK, http.MethodGet, zonePath+"/rrset", "")), &listed); err != nil {
		t.Fatal(err)
	}

	// The zone's NS and SOA records and one for each worker.
	if got := len(listed.ResourceRecordSets); got != 6 {
		t.Errorf("%d record sets, want 6", got)
	}
}
